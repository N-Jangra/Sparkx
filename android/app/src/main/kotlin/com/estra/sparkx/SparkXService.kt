package com.estra.sparkx

import android.app.ActivityManager
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat

/**
 * Keeps the process, and so the embedded server and any transfer, alive while
 * the user is in another app. While bytes are moving it also keeps the CPU and
 * Wi-Fi awake with the screen off.
 */
class SparkXService : Service() {
    private var wakeLock: PowerManager.WakeLock? = null
    private var wifiLock: WifiManager.WifiLock? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            quit()
            return START_NOT_STICKY
        }
        createChannels(this)
        val stop = PendingIntent.getService(
            this, 1, Intent(this, SparkXService::class.java).setAction(ACTION_STOP), PendingIntent.FLAG_IMMUTABLE
        )
        val busy = intent?.getBooleanExtra(EXTRA_BUSY, false) == true
        val notification = NotificationCompat.Builder(this, CHANNEL_RUNNING)
            .setSmallIcon(R.drawable.ic_launcher_foreground)
            .setContentTitle(if (busy) "SparkX is transferring" else "SparkX is running")
            .setContentText("Devices nearby can send to you")
            .setContentIntent(openApp(this))
            .addAction(0, "Stop", stop)
            .setOngoing(true)
            .build()
        val type = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE else 0
        ServiceCompat.startForeground(this, 1, notification, type)
        setAwake(busy)
        return START_NOT_STICKY
    }

    private fun setAwake(on: Boolean) {
        if (!on) {
            wakeLock?.takeIf { it.isHeld }?.release()
            wifiLock?.takeIf { it.isHeld }?.release()
            return
        }
        if (wakeLock == null) {
            wakeLock = (getSystemService(Context.POWER_SERVICE) as PowerManager)
                .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "sparkx:transfer").apply { setReferenceCounted(false) }
        }
        if (wifiLock == null) {
            @Suppress("DEPRECATION")
            wifiLock = (applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager)
                .createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "sparkx:transfer").apply { setReferenceCounted(false) }
        }
        wakeLock?.acquire(60 * 60 * 1000L) // released when the transfer ends
        wifiLock?.acquire()
    }

    private fun quit() {
        setAwake(false)
        (getSystemService(ACTIVITY_SERVICE) as ActivityManager).appTasks.forEach { it.finishAndRemoveTask() }
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        stopSelf()
        // Ends the Go server with the process.
        android.os.Process.killProcess(android.os.Process.myPid())
    }

    companion object {
        private const val ACTION_STOP = "com.estra.sparkx.STOP"
        private const val EXTRA_BUSY = "busy"
        private const val CHANNEL_RUNNING = "running"
        private const val CHANNEL_REQUESTS = "requests"

        fun start(context: Context, busy: Boolean = false) {
            val intent = Intent(context, SparkXService::class.java).putExtra(EXTRA_BUSY, busy)
            // Android refuses some starts from the background; the app keeps working without.
            runCatching { androidx.core.content.ContextCompat.startForegroundService(context, intent) }
        }

        /** Tells the user someone is waiting for an answer. */
        fun notifyRequest(context: Context, from: String) {
            createChannels(context)
            val notification = NotificationCompat.Builder(context, CHANNEL_REQUESTS)
                .setSmallIcon(R.drawable.ic_launcher_foreground)
                .setContentTitle("Incoming transfer")
                .setContentText("$from wants to send you something")
                .setContentIntent(openApp(context))
                .setAutoCancel(true)
                .build()
            runCatching { context.getSystemService(NotificationManager::class.java).notify(2, notification) }
        }

        private fun openApp(context: Context) = PendingIntent.getActivity(
            context, 0,
            Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE
        )

        private fun createChannels(context: Context) {
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
            val manager = context.getSystemService(NotificationManager::class.java)
            manager.createNotificationChannel(NotificationChannel(CHANNEL_RUNNING, "Running", NotificationManager.IMPORTANCE_LOW))
            manager.createNotificationChannel(NotificationChannel(CHANNEL_REQUESTS, "Incoming transfers", NotificationManager.IMPORTANCE_HIGH))
        }
    }
}
