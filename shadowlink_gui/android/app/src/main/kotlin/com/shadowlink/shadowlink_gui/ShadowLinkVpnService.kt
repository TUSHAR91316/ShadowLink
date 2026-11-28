package com.shadowlink.shadowlink_gui

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.Looper
import java.util.concurrent.Executors
import mobile.Mobile
import mobile.MobileNode

/**
 * Owns the ShadowLink engine for the lifetime of a connection.
 *
 * Two modes:
 *  - Device-wide VPN: a TUN interface captures every app's traffic and the Go
 *    engine carries it over circuits (TCP), resolves DNS through the exit, and
 *    drops other UDP so it cannot bypass the tunnel.
 *  - Proxy only: no TUN; apps that are pointed at 127.0.0.1:<port> are routed.
 *
 * Running as a foreground service keeps the connection alive when the app's
 * window is closed, as Android expects of a VPN.
 */
class ShadowLinkVpnService : VpnService() {

    companion object {
        const val ACTION_START = "com.shadowlink.action.START"
        const val ACTION_STOP = "com.shadowlink.action.STOP"
        const val EXTRA_PORT = "port"
        const val EXTRA_VPN = "vpn"

        private const val CHANNEL_ID = "shadowlink_connection"
        private const val NOTIFICATION_ID = 1080

        // TUN interface. 10.111.222.0/30 is a private range unlikely to collide
        // with real networks. The DNS address only needs to route into the
        // tunnel: the engine answers every UDP/53 query itself.
        private const val MTU = 1500
        private const val TUN_V4 = "10.111.222.1"
        private const val TUN_DNS = "10.111.222.2"

        /** The running engine, shared with MainActivity for stats. */
        @Volatile
        var node: MobileNode? = null
            private set

        @Volatile
        var vpnActive: Boolean = false
            private set

        /**
         * Called on the main thread when a start attempt finishes (error is null
         * on success) and with ("stopped", null) when the connection ends.
         */
        @Volatile
        var listener: ((event: String, error: String?) -> Unit)? = null
    }

    // One thread for engine calls keeps start and stop strictly ordered.
    private val engine = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                shutdown()
                return START_NOT_STICKY
            }
            ACTION_START -> {
                // Android requires startForeground within a few seconds of starting.
                startInForeground()
                val port = intent.getLongExtra(EXTRA_PORT, Mobile.defaultSOCKSPort())
                val wantVpn = intent.getBooleanExtra(EXTRA_VPN, true)
                engine.execute { start(port, wantVpn) }
            }
        }
        return START_NOT_STICKY
    }

    private fun start(port: Long, wantVpn: Boolean) {
        try {
            val n = node ?: Mobile.startEntryNode(port).also { node = it }
            if (wantVpn && !n.isVPNActive) {
                val tun = Builder()
                    .setSession("ShadowLink")
                    .setMtu(MTU)
                    // IPv4 only. Exit nodes are not guaranteed to have IPv6, and the
                    // userspace stack accepts each TCP flow before the circuit is
                    // built, so an IPv6 flow the exit cannot reach looks to apps like
                    // a connection that opens and then drops, not a failure to fall
                    // back from. With no IPv6 address, route or DNS server on this
                    // VPN, Android blocks IPv6 outright (we never call allowFamily),
                    // so it cannot leak around the tunnel and apps use IPv4 at once.
                    .addAddress(TUN_V4, 30)
                    .addRoute("0.0.0.0", 0)
                    .addDnsServer(TUN_DNS)
                    // The engine's own peer-to-peer sockets must reach the network
                    // directly; routing them into the tunnel would loop forever.
                    .addDisallowedApplication(packageName)
                    .setConfigureIntent(openAppIntent())
                    .establish()
                    ?: throw IllegalStateException(
                        "Android did not allow the VPN. Open ShadowLink and connect again to grant permission."
                    )
                // The Go engine takes ownership of the descriptor and closes it.
                n.startVPN(tun.detachFd().toLong(), MTU.toLong())
                vpnActive = true
            }
            updateNotification()
            post("started", null)
        } catch (e: Exception) {
            post("started", e.message ?: e.toString())
            shutdown()
        }
    }

    /** Called when the user turns the VPN off in system settings or another VPN starts. */
    override fun onRevoke() {
        shutdown()
    }

    override fun onDestroy() {
        shutdown()
        engine.shutdown()
        super.onDestroy()
    }

    private fun shutdown() {
        val n = node
        node = null
        val wasRunning = n != null || vpnActive
        vpnActive = false
        engine.execute {
            n?.stop()
            if (wasRunning) post("stopped", null)
        }
        stopForegroundCompat()
        stopSelf()
    }

    private fun post(event: String, error: String?) {
        main.post { listener?.invoke(event, error) }
    }

    // ─── Notification ──────────────────────────────────────────────────────────

    private fun startInForeground() {
        val notification = buildNotification(connecting = true)
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_SYSTEM_EXEMPTED)
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
    }

    private fun updateNotification() {
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        nm.notify(NOTIFICATION_ID, buildNotification(connecting = false))
    }

    @Suppress("DEPRECATION")
    private fun stopForegroundCompat() {
        if (Build.VERSION.SDK_INT >= 24) {
            stopForeground(STOP_FOREGROUND_REMOVE)
        } else {
            stopForeground(true)
        }
    }

    private fun buildNotification(connecting: Boolean): Notification {
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (Build.VERSION.SDK_INT >= 26 && nm.getNotificationChannel(CHANNEL_ID) == null) {
            nm.createNotificationChannel(
                NotificationChannel(CHANNEL_ID, "Connection status", NotificationManager.IMPORTANCE_LOW).apply {
                    description = "Shows while ShadowLink is routing your traffic"
                    setShowBadge(false)
                }
            )
        }

        val stopIntent = PendingIntent.getService(
            this, 1,
            Intent(this, ShadowLinkVpnService::class.java).setAction(ACTION_STOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

        val text = when {
            connecting -> "Joining the network…"
            vpnActive -> "All apps are routed through ShadowLink"
            else -> "Local proxy on 127.0.0.1:${node?.socksPort() ?: Mobile.defaultSOCKSPort()}"
        }

        @Suppress("DEPRECATION")
        val builder = if (Build.VERSION.SDK_INT >= 26) Notification.Builder(this, CHANNEL_ID) else Notification.Builder(this)
        return builder
            .setSmallIcon(R.drawable.ic_stat_shadowlink)
            .setContentTitle(if (connecting) "ShadowLink" else "ShadowLink is connected")
            .setContentText(text)
            .setContentIntent(openAppIntent())
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .addAction(Notification.Action.Builder(null, "Disconnect", stopIntent).build())
            .build()
    }

    private fun openAppIntent(): PendingIntent = PendingIntent.getActivity(
        this, 0,
        Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
    )
}
