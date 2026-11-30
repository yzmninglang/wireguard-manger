package top.ninglang.wgmanager

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import top.ninglang.wgmanager.ui.AccountDetailScreen
import top.ninglang.wgmanager.ui.AccountsScreen
import top.ninglang.wgmanager.ui.LoginScreen
import top.ninglang.wgmanager.ui.SettingsScreen
import top.ninglang.wgmanager.ui.SetupScreen
import top.ninglang.wgmanager.ui.WgManagerTheme

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            WgManagerTheme {
                val vm: AppViewModel = viewModel()
                AppRoot(vm)
            }
        }
    }
}

@Composable
private fun AppRoot(vm: AppViewModel) {
    val ui = vm.ui
    val snackbar = remember { SnackbarHostState() }

    LaunchedEffect(ui.error) {
        ui.error?.let {
            snackbar.showSnackbar(it)
            vm.clearError()
        }
    }
    LaunchedEffect(ui.message) {
        ui.message?.let {
            snackbar.showSnackbar(it)
            vm.clearMessage()
        }
    }

    val selected = ui.state?.accounts?.firstOrNull { it.id == ui.selectedAccountId }
    LaunchedEffect(ui.selectedAccountId, ui.state?.accounts) {
        if (ui.selectedAccountId != null && selected == null && ui.state != null) {
            vm.selectAccount(null)
        }
    }

    BackHandler(enabled = ui.screen == Screen.LOGIN) {
        vm.backToSetup()
    }
    BackHandler(enabled = ui.screen == Screen.MAIN && ui.showSettings) {
        vm.closeSettings()
    }
    BackHandler(enabled = ui.screen == Screen.MAIN && !ui.showSettings && selected != null) {
        vm.selectAccount(null)
    }

    Box(
        Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background)
    ) {
        when (ui.screen) {
            Screen.SETUP -> SetupScreen(vm)
            Screen.LOGIN -> LoginScreen(vm)
            Screen.MAIN -> when {
                ui.showSettings -> SettingsScreen(vm)
                selected != null -> AccountDetailScreen(vm, selected)
                else -> AccountsScreen(vm)
            }
        }

        SnackbarHost(
            hostState = snackbar,
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .navigationBarsPadding()
                .padding(16.dp),
        )
    }
}
