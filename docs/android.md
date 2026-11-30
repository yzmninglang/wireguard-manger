# Android 客户端

原生 Android 客户端（Kotlin + Jetpack Compose + Material 3），直接调用管理器的 HTTP API，不需要在手机上运行 WireGuard 服务端。

<p align="center">
  <img src="assets/android.png" alt="WG Manager Android" width="280">
</p>

## 要求

- Android 8.0（API 26）及以上
- 管理器 v1.3.1 及以上
- 手机能访问管理器的 HTTP/HTTPS 地址（同一局域网、WireGuard、Tailscale 或公网）

## 安装

从 [Releases](https://github.com/yzmninglang/wireguard-manger/releases/latest) 下载：

```text
wg-manager-android.apk
```

传到手机安装即可（需要允许安装未知来源应用）。包名 `top.ninglang.wgmanager`，当前版本 1.0.0。

## 使用

1. 打开 App，填写**服务器地址**和**端口**：
   - 地址可以只写 IP/域名：`192.168.54.1`
   - 也可以带协议：`https://vpn.example.com`
   - 端口默认 `8085`
2. 点「连接」，确认服务器信息后输入管理密码。
3. 登录后即可：
   - 查看账户总数、在线、冻结、超量、过期、即将到期
   - 查看每个账户的 IP、到期、最近握手、端点、流量、限速
   - 添加 / 编辑 / 删除账户，自动分配 IPv4 / IPv6
   - 冻结 / 解冻，设置有效期（永久、从现在起、在现到期上追加）
   - 重置流量，查看客户端 `.conf` 文本并复制
   - 显示配置二维码，用手机上的 WireGuard App 扫码导入
   - 修改 Endpoint、DNS、AllowedIPs、地址池、PSK、客户端 IPv6
   - 修改管理密码、退出登录
4. 列表每 15 秒自动刷新，也可以下拉/点刷新按钮手动刷新。

> App 不会保存管理密码，也不保存会话。App 被系统回收或手动退出后需要重新登录；这是有意的安全取舍。

## HTTP 与 HTTPS

管理器默认是 HTTP。Android 9 起默认禁止明文流量，本 App 通过 `usesCleartextTraffic="true"` 允许连接自建 HTTP 管理器。

- 局域网 / WireGuard / Tailscale 内使用 HTTP 可以接受。
- 公网暴露请给管理器配置 HTTPS 反向代理，然后在 App 里填 `https://域名`。
- 如果使用自签名证书，Android 默认不信任，需要把 CA 安装到系统信任区或改用受信任证书。

## 从源码构建

要求：JDK 17+、Android SDK Platform 35、Build-Tools 35。

```sh
cd android
./gradlew assembleDebug
```

APK 输出：

```text
android/app/build/outputs/apk/debug/app-debug.apk
```

国内网络如果 Gradle 下载慢，可把 `android/gradle/wrapper/gradle-wrapper.properties` 里的
`distributionUrl` 换成腾讯镜像：

```properties
distributionUrl=https\://mirrors.cloud.tencent.com/gradle/gradle-8.10.2-bin.zip
```

### 构建签名的 release APK

仓库不包含签名密钥。用自己的密钥：

```sh
keytool -genkeypair -v \
  -keystore android/keystore/release.jks \
  -storetype PKCS12 -alias wgmanager \
  -keyalg RSA -keysize 2048 -validity 10000

cat > android/keystore.properties <<EOF
storeFile=keystore/release.jks
storePassword=你的密码
keyAlias=wgmanager
keyPassword=你的密码
EOF

cd android && ./gradlew assembleRelease
```

输出 `android/app/build/outputs/apk/release/app-release.apk`。

> `keystore.properties` 和 `android/keystore/` 已在 `.gitignore` 中，不会被提交。请自行备份密钥；丢失后将无法覆盖安装升级。

## 项目结构

```text
android/
  app/src/main/java/top/ninglang/wgmanager/
    Api.kt                  HTTP API 客户端与数据模型（OkHttp + Gson）
    AppViewModel.kt         登录、会话、自动刷新、账户/设置操作
    MainActivity.kt         入口、页面切换、返回键、Snackbar
    ui/
      AuthScreens.kt        服务器地址 / 登录
      AccountsScreen.kt     统计、账户列表、搜索
      AccountDetailScreen.kt 详情、事件、配置、二维码、续期
      Dialogs.kt            添加/编辑、删除、有效期、配置、二维码
      SettingsScreen.kt     客户端设置、服务器信息、改密码
      Common.kt             状态徽章、格式化、通用卡片
      Theme.kt              Material 3 深色/浅色主题
```

技术栈：Kotlin 2.0、Jetpack Compose（BOM 2024.12）、Material 3、OkHttp 4.12、Gson 2.10，minSdk 26 / targetSdk 35。

## 排错

| 现象 | 处理 |
|---|---|
| 连接失败 | 确认地址/端口、管理器 `:8085` 可访问、手机与管理器网络互通（同一 Wi-Fi / Tailscale / WG） |
| 登录提示密码错误 | 与网页端同一个管理密码；连续失败 5 次会锁定 60 秒 |
| 一直提示会话过期 | 管理器重启或修改了密码，重新登录 |
| 二维码失败 | 该账户是旧配置导入、服务器没有保存客户端私钥，无法导出配置 |
| 限速不生效 | 内核模式需要 `tc` 支持；旧内核请使用服务端用户态 `wgshim` |
| HTTPS 连接失败 | 自签名证书不被 Android 信任，改用受信任证书或安装 CA |
