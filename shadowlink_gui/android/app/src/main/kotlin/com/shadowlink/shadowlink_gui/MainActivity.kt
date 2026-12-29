package com.shadowlink.shadowlink_gui

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {

    companion object {
        // Must match kDaemonChannel, kMethod* and kArg* in lib/config/app_config.dart.
        private const val CHANNEL = "com.shadowlink/daemon"
        private const val DEFAULT_SOCKS_PORT = 1080L
        private const val METHOD_START = "start"
        private const val METHOD_STOP = "stop"
        private const val METHOD_STATS = "stats"
        private const val METHOD_STOPPED = "stopped" // native → Dart
        private const val ARG_PORT = "port"
        private const val ARG_VPN = "vpn"

        private const val REQ_VPN_CONSENT = 4201
        private const val REQ_NOTIFICATIONS = 4202
    }

    private var channel: MethodChannel? = null
    private val serviceListener: (String, String?) -> Unit = { event, error -> onServiceEvent(event, error) }

    /** A start request waiting for VPN consent or for the service to come up. */
    private var pendingResult: MethodChannel.Result? = null
    private var pendingPort: Long = DEFAULT_SOCKS_PORT

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)

        val ch = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, CHANNEL)
        channel = ch
        ShadowLinkVpnService.listener = serviceListener

        ch.setMethodCallHandler { call, result ->
            when (call.method) {
                METHOD_START -> {
                    if (pendingResult != null) {
                        result.error("BUSY", "A connection is already starting.", null)
                        return@setMethodCallHandler
                    }
                    pendingPort = call.argument<Int>(ARG_PORT)?.toLong() ?: DEFAULT_SOCKS_PORT
                    val wantVpn = call.argument<Boolean>(ARG_VPN) ?: true
                    pendingResult = result
                    requestNotificationPermission()
                    if (wantVpn) {
                        // Android asks the user once; afterwards prepare() returns null.
                        val consent = VpnService.prepare(this)
                        if (consent != null) {
                            @Suppress("DEPRECATION")
                            startActivityForResult(consent, REQ_VPN_CONSENT)
                        } else {
                            launchService(vpn = true)
                        }
                    } else {
                        launchService(vpn = false)
                    }
                }
                METHOD_STOP -> {
                    ShadowLinkVpnService.stop()
                    result.success(true)
                }
                METHOD_STATS -> result.success(ShadowLinkVpnService.node?.statsJSON())
                else -> result.notImplemented()
            }
        }
    }

    private fun launchService(vpn: Boolean) {
        val intent = Intent(this, ShadowLinkVpnService::class.java)
            .setAction(ShadowLinkVpnService.ACTION_START)
            .putExtra(ShadowLinkVpnService.EXTRA_PORT, pendingPort)
            .putExtra(ShadowLinkVpnService.EXTRA_VPN, vpn)
            .putExtra(ShadowLinkVpnService.EXTRA_GENERATION, ShadowLinkVpnService.generation)
        try {
            if (Build.VERSION.SDK_INT >= 26) startForegroundService(intent) else startService(intent)
        } catch (e: Exception) {
            finishPending(e.message ?: "Could not start the ShadowLink service.")
        }
    }

    private fun onServiceEvent(event: String, error: String?) {
        when (event) {
            "started" -> finishPending(error)
            "stopped" -> {
                pendingResult?.error("CANCELLED", "The connection was cancelled.", null)
                pendingResult = null
                channel?.invokeMethod(METHOD_STOPPED, null)
            }
        }
    }

    private fun finishPending(error: String?) {
        val result = pendingResult ?: return
        pendingResult = null
        if (error == null) {
            result.success(true)
        } else {
            result.error("DAEMON_ERROR", error, null)
        }
    }

    @Deprecated("Uses the platform activity-result API that FlutterActivity forwards.")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode == REQ_VPN_CONSENT) {
            // Stopped while the dialog was open.
            if (pendingResult == null) return
            if (resultCode == RESULT_OK) {
                launchService(vpn = true)
            } else {
                pendingResult?.error(
                    "VPN_DENIED",
                    "Android did not allow ShadowLink to set up a VPN. Connect again and choose OK to route all apps.",
                    null,
                )
                pendingResult = null
            }
            return
        }
        @Suppress("DEPRECATION")
        super.onActivityResult(requestCode, resultCode, data)
    }

    /** Asks once on Android 13+ so the "connected" notification is visible. */
    private fun requestNotificationPermission() {
        if (Build.VERSION.SDK_INT >= 33 &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIFICATIONS)
        }
    }

    override fun onDestroy() {
        // The connection lives in the service and keeps running; only detach the UI.
        if (ShadowLinkVpnService.listener === serviceListener) {
            ShadowLinkVpnService.listener = null
        }
        pendingResult = null
        channel = null
        super.onDestroy()
    }
}
