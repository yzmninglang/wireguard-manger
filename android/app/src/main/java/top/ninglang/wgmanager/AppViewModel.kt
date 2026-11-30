package top.ninglang.wgmanager

import android.app.Application
import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.net.URI

enum class Screen { SETUP, LOGIN, MAIN }

data class UiState(
    val screen: Screen = Screen.SETUP,
    val host: String = "",
    val port: String = "8085",
    val baseUrl: String = "",
    val loading: Boolean = false,
    val error: String? = null,
    val message: String? = null,
    val state: AppState? = null,
    val needsPasswordChange: Boolean = false,
    val selectedAccountId: String? = null,
    val showSettings: Boolean = false,
)

data class AccountDraft(
    val name: String = "",
    val email: String = "",
    val note: String = "",
    val quotaGiB: String = "0",
    val downMbps: String = "0",
    val upMbps: String = "0",
    val extraAllowedIPs: String = "",
    val psk: Boolean = true,
    val expiryDays: String = "0",
)

class AppViewModel(app: Application) : AndroidViewModel(app) {
    private val prefs = app.getSharedPreferences("wg_manager", Context.MODE_PRIVATE)
    private var api: ApiClient? = null
    private var refreshJob: Job? = null

    var ui by mutableStateOf(
        UiState(
            host = prefs.getString("host", "") ?: "",
            port = prefs.getString("port", "8085") ?: "8085",
        )
    )
        private set

    fun setHost(value: String) {
        ui = ui.copy(host = value)
    }

    fun setPort(value: String) {
        ui = ui.copy(port = value.filter { it.isDigit() }.take(5))
    }

    fun connect() {
        val base = try {
            normalizeBaseUrl(ui.host, ui.port)
        } catch (e: Exception) {
            ui = ui.copy(error = e.message ?: "服务器地址不正确")
            return
        }
        viewModelScope.launch {
            ui = ui.copy(loading = true, error = null)
            val client = ApiClient(base)
            val ok = client.health()
            if (!ok) {
                ui = ui.copy(
                    loading = false,
                    error = "无法连接 $base，请检查地址、端口、网络或服务是否启动",
                )
                return@launch
            }
            api = client
            prefs.edit().putString("host", ui.host).putString("port", ui.port).apply()
            ui = ui.copy(screen = Screen.LOGIN, baseUrl = base, loading = false)
        }
    }

    fun login(password: String) {
        val client = api ?: return
        if (password.isBlank()) {
            ui = ui.copy(error = "请输入管理密码")
            return
        }
        viewModelScope.launch {
            ui = ui.copy(loading = true, error = null)
            try {
                val resp = client.login(password)
                val state = client.state()
                ui = ui.copy(
                    screen = Screen.MAIN,
                    loading = false,
                    state = state,
                    needsPasswordChange = resp.needsPasswordChange || state.needsPasswordChange,
                )
                startRefresh()
            } catch (e: Exception) {
                ui = ui.copy(loading = false, error = humanError(e))
            }
        }
    }

    fun backToSetup() {
        refreshJob?.cancel()
        api = null
        ui = ui.copy(screen = Screen.SETUP, state = null, error = null, message = null)
    }

    fun logout() {
        val client = api
        refreshJob?.cancel()
        viewModelScope.launch {
            client?.logout()
            api = null
            ui = ui.copy(
                screen = Screen.LOGIN,
                state = null,
                selectedAccountId = null,
                showSettings = false,
                error = null,
                message = null,
            )
        }
    }

    fun refresh(showSpinner: Boolean = false) {
        val client = api ?: return
        viewModelScope.launch {
            if (showSpinner) ui = ui.copy(loading = true, error = null)
            try {
                val state = client.state()
                ui = ui.copy(
                    loading = false,
                    state = state,
                    needsPasswordChange = state.needsPasswordChange,
                )
            } catch (e: Exception) {
                handleRefreshError(e)
            }
        }
    }

    private fun startRefresh() {
        refreshJob?.cancel()
        refreshJob = viewModelScope.launch {
            while (isActive) {
                delay(15_000)
                val client = api ?: break
                try {
                    val state = client.state()
                    ui = ui.copy(
                        state = state,
                        needsPasswordChange = state.needsPasswordChange,
                    )
                } catch (e: Exception) {
                    if (e is ApiException && e.status == 401) {
                        sessionExpired()
                        break
                    }
                    // 其它错误静默，保留上一次数据
                }
            }
        }
    }

    private fun sessionExpired() {
        refreshJob?.cancel()
        ui = ui.copy(
            screen = Screen.LOGIN,
            state = null,
            selectedAccountId = null,
            error = "会话已过期，请重新登录",
        )
    }

    private fun handleRefreshError(e: Exception) {
        if (e is ApiException && e.status == 401) {
            sessionExpired()
        } else {
            ui = ui.copy(loading = false, error = humanError(e))
        }
    }

    fun selectAccount(id: String?) {
        ui = ui.copy(selectedAccountId = id)
    }

    fun openSettings() {
        ui = ui.copy(showSettings = true)
    }

    fun closeSettings() {
        ui = ui.copy(showSettings = false)
    }

    fun createAccount(draft: AccountDraft, onSuccess: () -> Unit) {
        val client = api ?: return
        val req = try {
            CreateAccountRequest(
                name = draft.name.trim(),
                email = draft.email.trim(),
                note = draft.note.trim(),
                expirySeconds = draft.expiryDays.toLongOrNull()?.takeIf { it > 0 }?.times(86_400),
                extraAllowedIPs = splitIPs(draft.extraAllowedIPs),
                quotaBytes = gibToBytes(draft.quotaGiB),
                rateDownKbps = mbpsToKbps(draft.downMbps),
                rateUpKbps = mbpsToKbps(draft.upMbps),
                psk = draft.psk,
            )
        } catch (e: Exception) {
            ui = ui.copy(error = e.message)
            return
        }
        if (req.name.isEmpty()) {
            ui = ui.copy(error = "名称不能为空")
            return
        }
        runAction("账户已创建", onSuccess) { client.createAccount(req) }
    }

    fun updateAccount(id: String, draft: AccountDraft, onSuccess: () -> Unit) {
        val client = api ?: return
        if (draft.name.isBlank()) {
            ui = ui.copy(error = "名称不能为空")
            return
        }
        val req = UpdateAccountRequest(
            name = draft.name.trim(),
            email = draft.email.trim(),
            note = draft.note.trim(),
            extraAllowedIPs = splitIPs(draft.extraAllowedIPs),
            quotaBytes = gibToBytes(draft.quotaGiB),
            rateDownKbps = mbpsToKbps(draft.downMbps),
            rateUpKbps = mbpsToKbps(draft.upMbps),
        )
        runAction("账户已更新", onSuccess) { client.updateAccount(id, req) }
    }

    fun deleteAccount(id: String, onSuccess: () -> Unit) {
        runAction("账户已删除", onSuccess) { it.deleteAccount(id) }
    }

    fun setFrozen(id: String, frozen: Boolean) {
        runAction(if (frozen) "账户已冻结" else "账户已解冻") {
            it.setFrozen(id, frozen)
        }
    }

    fun renew(id: String, mode: String, amount: Long, unit: String, onSuccess: () -> Unit) {
        val seconds = if (mode == "never") 0 else amount * if (unit == "days") 86_400 else 3_600
        runAction("有效期已更新", onSuccess) { it.renew(id, mode, seconds) }
    }

    fun resetTraffic(id: String) {
        runAction("流量已重置") { it.resetTraffic(id) }
    }

    fun saveSettings(settings: Settings, onSuccess: () -> Unit) {
        runAction("设置已保存", onSuccess) { it.saveSettings(settings) }
    }

    fun changePassword(current: String, new: String, confirm: String, onSuccess: () -> Unit) {
        if (new.length < 8) {
            ui = ui.copy(error = "新密码至少 8 位")
            return
        }
        if (new != confirm) {
            ui = ui.copy(error = "两次输入的新密码不一致")
            return
        }
        runAction("密码已修改", onSuccess) { it.changePassword(current, new) }
    }

    fun fetchConfig(id: String, onResult: (Result<ConfigEnvelope>) -> Unit) {
        val client = api ?: return
        viewModelScope.launch {
            onResult(runCatching { client.config(id) })
        }
    }

    fun fetchQr(id: String, onResult: (Result<ByteArray>) -> Unit) {
        val client = api ?: return
        viewModelScope.launch {
            onResult(runCatching { client.qrPng(id) })
        }
    }

    fun clearError() {
        ui = ui.copy(error = null)
    }

    fun clearMessage() {
        ui = ui.copy(message = null)
    }

    private fun runAction(
        successMessage: String? = null,
        onSuccess: (() -> Unit)? = null,
        block: suspend (ApiClient) -> Unit,
    ) {
        val client = api ?: return
        viewModelScope.launch {
            ui = ui.copy(loading = true, error = null)
            try {
                block(client)
                val state = client.state()
                ui = ui.copy(
                    loading = false,
                    state = state,
                    needsPasswordChange = state.needsPasswordChange,
                    message = successMessage,
                )
                onSuccess?.invoke()
            } catch (e: Exception) {
                ui = ui.copy(loading = false, error = humanError(e))
                if (e is ApiException && e.status == 401) sessionExpired()
            }
        }
    }

    private fun humanError(e: Exception): String = when (e) {
        is ApiException -> e.message ?: "请求失败"
        is java.net.UnknownHostException -> "无法解析服务器地址"
        is java.net.ConnectException -> "无法连接服务器，请检查地址和端口"
        else -> e.message ?: "操作失败"
    }

    private fun splitIPs(raw: String): List<String> =
        raw.split(',', '，', '\n', ' ').map { it.trim() }.filter { it.isNotEmpty() }

    private fun gibToBytes(raw: String): Long {
        val v = raw.trim().toDoubleOrNull() ?: 0.0
        if (v <= 0) return 0
        return (v * 1024.0 * 1024.0 * 1024.0).toLong()
    }

    private fun mbpsToKbps(raw: String): Int {
        val v = raw.trim().toDoubleOrNull() ?: 0.0
        if (v <= 0) return 0
        return (v * 1024).toInt()
    }

    companion object {
        fun normalizeBaseUrl(hostRaw: String, portRaw: String): String {
            var h = hostRaw.trim().trimEnd('/')
            if (h.isEmpty()) throw IllegalArgumentException("请输入服务器地址")
            if (!h.startsWith("http://") && !h.startsWith("https://")) h = "http://$h"
            val uri = try {
                URI(h)
            } catch (_: Exception) {
                throw IllegalArgumentException("服务器地址格式不正确")
            }
            val scheme = uri.scheme?.lowercase() ?: "http"
            val host = uri.host ?: throw IllegalArgumentException("服务器地址格式不正确")
            val port = if (uri.port > 0) uri.port else portRaw.trim().toIntOrNull()
            if (port == null || port !in 1..65535) throw IllegalArgumentException("端口需在 1-65535 之间")
            val hostOut = if (host.contains(':')) "[$host]" else host
            return "$scheme://$hostOut:$port"
        }
    }
}
