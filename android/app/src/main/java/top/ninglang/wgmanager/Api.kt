package top.ninglang.wgmanager

import com.google.gson.Gson
import com.google.gson.GsonBuilder
import com.google.gson.JsonParser
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.Cookie
import okhttp3.CookieJar
import okhttp3.HttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.IOException
import java.util.concurrent.TimeUnit

// ---------- 与服务端 stateView / accountView 对应的数据模型 ----------

data class Stats(
    val total: Int = 0,
    val online: Int = 0,
    val frozen: Int = 0,
    val expired: Int = 0,
    val expiring: Int = 0,
    val quota: Int = 0,
    val unapplied: Int = 0,
)

data class ServerInfo(
    val iface: String = "",
    val publicKey: String = "",
    val listenPort: Int = 0,
    val addresses: List<String>? = null,
    val endpoint: String = "",
    val confPath: String = "",
    val dataDir: String = "",
    val version: String = "",
    val startedAt: String? = null,
    val dryRun: Boolean = false,
    val wgError: String = "",
    val lastApplyError: String = "",
    val tcSupported: Boolean = false,
    val rateMode: String = "",
)

data class Settings(
    val endpoint: String = "",
    val dns: List<String>? = null,
    val clientAllowedIPs: List<String>? = null,
    val persistentKeepalive: Int = 25,
    val mtu: Int = 0,
    val v4cidr: String = "192.168.54.0/24",
    val v6prefix: String = "fd23:23:24::/64",
    val usePsk: Boolean = true,
    val clientIPv6: Boolean = true,
)

data class Event(
    val at: String = "",
    val kind: String = "",
    val detail: String? = null,
)

data class Account(
    val id: String = "",
    val name: String = "",
    val email: String = "",
    val note: String = "",
    val publicKey: String = "",
    val ipv4: String = "",
    val ipv6: String? = null,
    val extraAllowedIPs: List<String>? = null,
    val createdAt: String? = null,
    val updatedAt: String? = null,
    val expiresAt: String? = null,
    val quotaBytes: Long = 0,
    val usedBytes: Long = 0,
    val quotaExceeded: Boolean = false,
    val rateDownKbps: Int = 0,
    val rateUpKbps: Int = 0,
    val manualFrozen: Boolean = false,
    val imported: Boolean = false,
    val exportable: Boolean = true,
    val applied: Boolean = false,
    val status: String = "offline",
    val online: Boolean = false,
    val lastHandshake: String? = null,
    val lastSeen: String? = null,
    val endpoint: String = "",
    val rx: Long = 0,
    val tx: Long = 0,
    val events: List<Event>? = null,
)

data class AppState(
    val now: String? = null,
    val csrf: String? = null,
    val needsPasswordChange: Boolean = false,
    val server: ServerInfo = ServerInfo(),
    val settings: Settings = Settings(),
    val accounts: List<Account>? = null,
    val stats: Stats = Stats(),
)

data class LoginResponse(
    val ok: Boolean = false,
    val csrf: String = "",
    val needsPasswordChange: Boolean = false,
)

data class LoginRequest(val password: String)

data class AccountEnvelope(
    val account: Account,
    val warning: String? = null,
)

data class ConfigEnvelope(
    val config: String = "",
    val filename: String = "",
)

data class DeleteResponse(
    val ok: Boolean = false,
    val name: String? = null,
    val warning: String? = null,
)

data class CreateAccountRequest(
    val name: String,
    val email: String = "",
    val note: String = "",
    val expirySeconds: Long? = null,
    val extraAllowedIPs: List<String> = emptyList(),
    val quotaBytes: Long = 0,
    val rateDownKbps: Int = 0,
    val rateUpKbps: Int = 0,
    val psk: Boolean = true,
)

data class UpdateAccountRequest(
    val name: String,
    val email: String = "",
    val note: String = "",
    val extraAllowedIPs: List<String> = emptyList(),
    val quotaBytes: Long = 0,
    val rateDownKbps: Int = 0,
    val rateUpKbps: Int = 0,
)

data class ExpiryRequest(val mode: String, val seconds: Long = 0)

data class FreezeRequest(val frozen: Boolean)

data class PasswordRequest(val current: String, val new: String)

class ApiException(val status: Int, message: String) : IOException(message)

/**
 * 管理器 HTTP API 客户端。会话 cookie 保存在内存里，密码不会落盘。
 */
class ApiClient(val baseUrl: String) {
    private val gson: Gson = GsonBuilder().create()
    private val cookieJar = MemoryCookieJar()
    private val client = OkHttpClient.Builder()
        .cookieJar(cookieJar)
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(30, TimeUnit.SECONDS)
        .writeTimeout(30, TimeUnit.SECONDS)
        .followRedirects(true)
        .build()

    @Volatile
    private var csrf: String? = null

    suspend fun health(): Boolean = withContext(Dispatchers.IO) {
        try {
            val req = Request.Builder().url("$baseUrl/healthz").get().build()
            client.newCall(req).execute().use { it.isSuccessful }
        } catch (_: Exception) {
            false
        }
    }

    suspend fun login(password: String): LoginResponse {
        val resp = postJson("/api/login", LoginRequest(password), LoginResponse::class.java, auth = false)
        csrf = resp.csrf
        return resp
    }

    suspend fun state(): AppState {
        val state = getJson("/api/state", AppState::class.java)
        state.csrf?.let { csrf = it }
        return state
    }

    suspend fun createAccount(req: CreateAccountRequest): AccountEnvelope =
        postJson("/api/accounts", req, AccountEnvelope::class.java)

    suspend fun updateAccount(id: String, req: UpdateAccountRequest): AccountEnvelope =
        patchJson("/api/accounts/$id", req, AccountEnvelope::class.java)

    suspend fun deleteAccount(id: String): DeleteResponse =
        deleteJson("/api/accounts/$id", DeleteResponse::class.java)

    suspend fun setFrozen(id: String, frozen: Boolean): AccountEnvelope =
        postJson("/api/accounts/$id/freeze", FreezeRequest(frozen), AccountEnvelope::class.java)

    suspend fun renew(id: String, mode: String, seconds: Long): AccountEnvelope =
        postJson("/api/accounts/$id/expiry", ExpiryRequest(mode, seconds), AccountEnvelope::class.java)

    suspend fun resetTraffic(id: String): AccountEnvelope =
        postJson("/api/accounts/$id/traffic/reset", null, AccountEnvelope::class.java)

    suspend fun config(id: String): ConfigEnvelope =
        getJson("/api/accounts/$id/config", ConfigEnvelope::class.java)

    suspend fun qrPng(id: String): ByteArray = withContext(Dispatchers.IO) {
        executeBytes(Request.Builder().url("$baseUrl/api/accounts/$id/qr.png").get().build())
    }

    suspend fun saveSettings(settings: Settings) {
        postVoid("/api/settings", settings)
    }

    suspend fun changePassword(current: String, new: String) {
        postVoid("/api/password", PasswordRequest(current, new))
    }

    suspend fun logout() {
        try {
            postVoid("/api/logout", null)
        } catch (_: Exception) {
            // 忽略退出失败
        }
    }

    // ---------- 请求实现 ----------

    private suspend fun <T> getJson(path: String, cls: Class<T>): T = withContext(Dispatchers.IO) {
        val req = Request.Builder().url(baseUrl + path).get().build()
        val body = execute(req)
        gson.fromJson(body, cls)
    }

    private suspend fun postVoid(path: String, payload: Any?): Unit = withContext(Dispatchers.IO) {
        val json = if (payload == null) "" else gson.toJson(payload)
        val req = Request.Builder()
            .url(baseUrl + path)
            .post(json.toRequestBody(JSON))
            .addCsrf()
            .build()
        execute(req)
        Unit
    }

    private suspend fun <T> postJson(
        path: String,
        payload: Any?,
        cls: Class<T>,
        auth: Boolean = true,
    ): T = withContext(Dispatchers.IO) {
        val json = if (payload == null) "" else gson.toJson(payload)
        val req = Request.Builder()
            .url(baseUrl + path)
            .post(json.toRequestBody(JSON))
            .apply { if (auth) addCsrf() }
            .build()
        val body = execute(req)
        gson.fromJson(body, cls)
    }

    private suspend fun <T> patchJson(path: String, payload: Any, cls: Class<T>): T =
        withContext(Dispatchers.IO) {
            val req = Request.Builder()
                .url(baseUrl + path)
                .patch(gson.toJson(payload).toRequestBody(JSON))
                .addCsrf()
                .build()
            gson.fromJson(execute(req), cls)
        }

    private suspend fun <T> deleteJson(path: String, cls: Class<T>): T =
        withContext(Dispatchers.IO) {
            val req = Request.Builder()
                .url(baseUrl + path)
                .delete()
                .addCsrf()
                .build()
            gson.fromJson(execute(req), cls)
        }

    private fun Request.Builder.addCsrf(): Request.Builder {
        csrf?.takeIf { it.isNotBlank() }?.let { header("X-CSRF-Token", it) }
        return this
    }

    private fun execute(req: Request): String = executeBytes(req).toString(Charsets.UTF_8)

    private fun executeBytes(req: Request): ByteArray {
        client.newCall(req).execute().use { resp ->
            val bytes = resp.body?.bytes() ?: ByteArray(0)
            if (!resp.isSuccessful) {
                val text = bytes.toString(Charsets.UTF_8)
                throw ApiException(resp.code, parseError(text, resp.code))
            }
            return bytes
        }
    }

    private fun parseError(body: String, code: Int): String {
        return try {
            val obj = JsonParser.parseString(body).asJsonObject
            obj.get("error")?.asString ?: "请求失败（HTTP $code）"
        } catch (_: Exception) {
            if (body.isBlank()) "请求失败（HTTP $code）" else body.take(300)
        }
    }

    private class MemoryCookieJar : CookieJar {
        private val store = mutableMapOf<String, List<Cookie>>()

        override fun saveFromResponse(url: HttpUrl, cookies: List<Cookie>) {
            if (cookies.isNotEmpty()) store[url.host] = cookies
        }

        override fun loadForRequest(url: HttpUrl): List<Cookie> =
            store[url.host].orEmpty().filter { it.matches(url) }
    }

    companion object {
        private val JSON = "application/json; charset=utf-8".toMediaType()
    }
}
