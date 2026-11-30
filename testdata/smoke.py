import json
import sys
import time
import urllib.error
import urllib.request
import http.cookiejar

BASE = "http://127.0.0.1:18085"
CONF = "testdata/wg0.conf"


def open_conf():
    with open(CONF, encoding="utf-8") as f:
        return f.read()


cj = http.cookiejar.CookieJar()
opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(cj))


def http(path, method="GET", body=None, csrf=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method)
    if data is not None:
        req.add_header("Content-Type", "application/json")
    if csrf:
        req.add_header("X-CSRF-Token", csrf)
    try:
        with opener.open(req) as resp:
            return resp.status, resp.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()


def api(path, method="GET", body=None, csrf=None):
    code, raw = http(path, method, body, csrf)
    try:
        data = json.loads(raw.decode())
    except Exception:
        data = {"_raw": raw[:200]}
    if code >= 400:
        raise AssertionError(f"{method} {path} -> {code}: {data}")
    return data


failures = []


def check(name, cond, extra=""):
    if cond:
        print(f"  ok  {name}")
    else:
        print(f"FAIL  {name} {extra}")
        failures.append(name)


pw = open("testdata/data/initial-password.txt", encoding="utf-8").read().strip()
if len(sys.argv) > 1:
    pw = sys.argv[1]

print("== 登录 ==")
login = api("/api/login", "POST", {"password": pw})
csrf = login["csrf"]
check("登录成功并返回 csrf", bool(csrf))

print("== CSRF 防护 ==")
code, _ = http("/api/accounts", "POST", {"name": "x"})
check("缺少 CSRF 头被拒绝", code == 403, code)

print("== 初始状态 ==")
st = api("/api/state")
check("导入 2 个账户", st["stats"]["total"] == 2, st["stats"])
check("state 返回 csrf", st["csrf"] == csrf)

print("== 设置端点（供客户端配置使用） ==")
api("/api/settings", "POST", {
    "endpoint": "hinas-v4.ninglang.top:53",
    "dns": ["114.114.114.114", "2400:3200::1"],
    "clientAllowedIPs": ["0.0.0.0/0", "::/0"],
    "persistentKeepalive": 25,
    "mtu": 0,
    "v4cidr": "192.168.54.0/24",
    "v6prefix": "fd23:23:24::/64",
    "usePsk": True,
}, csrf)

print("== 创建账户（4 秒后到期） ==")
created = api("/api/accounts", "POST", {
    "name": "冒烟测试机",
    "email": "a@b.c",
    "note": "smoke",
    "expirySeconds": 4,
    "extraAllowedIPs": [],
    "psk": True,
}, csrf)
acc = created["account"]
check("自动分配 IPv4 .2", acc["ipv4"] == "192.168.54.2", acc["ipv4"])
check("IPv6 跳过已占用 ::2（mza）", acc["ipv6"] == "fd23:23:24::3", acc["ipv6"])
check("到期时间已设置", acc["expiresAt"] is not None)
check("配置写入磁盘", acc["publicKey"] in open_conf())
check("状态为离线", acc["status"] == "offline", acc["status"])

print("== 导出客户端配置 ==")
cfg = api(f"/api/accounts/{acc['id']}/config")
check("配置含 PrivateKey", "PrivateKey = " in cfg["config"])
check("配置含 Endpoint", "Endpoint = hinas-v4.ninglang.top:53" in cfg["config"])
check("配置含 PSK", "PresharedKey = " in cfg["config"])
check("文件名合法", cfg["filename"].endswith(".conf"), cfg["filename"])

print("== 等待到期自动冻结 ==")
time.sleep(24)
st = api("/api/state")
a = next(x for x in st["accounts"] if x["id"] == acc["id"])
check("状态为已过期", a["status"] == "expired", a["status"])
check("已从运行配置移除", a["applied"] is False)
check("落盘配置中不存在", acc["publicKey"] not in open_conf())

print("== 续期 1 小时 ==")
r = api(f"/api/accounts/{acc['id']}/expiry", "POST", {"mode": "now", "seconds": 3600}, csrf)
check("恢复为离线（未冻结）", r["account"]["status"] == "offline", r["account"]["status"])
check("重新写回配置", acc["publicKey"] in open_conf())

print("== 手动冻结 / 解冻 ==")
r = api(f"/api/accounts/{acc['id']}/freeze", "POST", {"frozen": True}, csrf)
check("冻结后状态 frozen", r["account"]["status"] == "frozen")
check("冻结后不在配置中", acc["publicKey"] not in open_conf())
r = api(f"/api/accounts/{acc['id']}/freeze", "POST", {"frozen": False}, csrf)
check("解冻后恢复在线配置", r["account"]["status"] == "offline" and acc["publicKey"] in open_conf())

print("== 编辑账户 ==")
r = api(f"/api/accounts/{acc['id']}", "PATCH", {
    "name": "改名后", "email": "", "note": "edited",
    "extraAllowedIPs": ["192.168.64.0/24"],
}, csrf)
check("名称已更新", r["account"]["name"] == "改名后")
check("额外路由写入配置", "192.168.64.0/24" in open_conf())

print("== 删除账户 ==")
api(f"/api/accounts/{acc['id']}", "DELETE", None, csrf)
st = api("/api/state")
check("账户已删除", st["stats"]["total"] == 2)
check("删除后不在配置中", acc["publicKey"] not in open_conf())

print("== 修改设置 ==")
r = api("/api/settings", "POST", {
    "endpoint": "vpn.example.com:51820",
    "dns": ["1.1.1.1", "2606:4700:4700::1111"],
    "clientAllowedIPs": ["0.0.0.0/0", "::/0"],
    "persistentKeepalive": 20,
    "mtu": 0,
    "v4cidr": "192.168.54.0/24",
    "v6prefix": "fd23:23:24::/64",
    "usePsk": True,
}, csrf)
check("Endpoint 已更新", r["settings"]["endpoint"] == "vpn.example.com:51820")

print("== 修改密码 ==")
r = api("/api/password", "POST", {"current": pw, "new": "new-password-123"}, csrf)
newcsrf = r["csrf"]
check("密码修改返回新 csrf", newcsrf != csrf)
code, _ = http("/api/login", "POST", {"password": pw})
check("旧密码登录失败", code == 401, code)
code, _ = http("/api/login", "POST", {"password": "new-password-123"})
check("新密码登录成功", code == 200, code)
csrf = json.loads(http("/api/login", "POST", {"password": "new-password-123"})[1])["csrf"]
st = api("/api/state")
check("修改密码后会话仍有效（新 cookie）", st["stats"]["total"] == 2)

print("== 登录限速 ==")
for _ in range(5):
    http("/api/login", "POST", {"password": "wrong-password"})
code, raw = http("/api/login", "POST", {"password": "new-password-123"})
check("连续失败后触发 429", code == 429, code)

print()
if failures:
    print("失败项:", failures)
    sys.exit(1)
print("全部通过")
