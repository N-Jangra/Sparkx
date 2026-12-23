package com.estra.sparkx

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.content.ContentValues
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.net.Uri
import android.os.Bundle
import android.net.wifi.WifiManager
import android.webkit.JavascriptInterface
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebChromeClient
import android.webkit.ValueCallback
import android.webkit.WebViewClient
import android.widget.Toast
import androidx.documentfile.provider.DocumentFile
import com.estra.sparkx.mobile.mobile.FileOut
import com.estra.sparkx.mobile.mobile.FileSink
import com.estra.sparkx.mobile.mobile.Handle
import com.estra.sparkx.mobile.mobile.Mobile
import java.io.File
import java.io.OutputStream

class MainActivity : Activity() {
    private var web: WebView? = null
    private var pendingDirectory: String? = null
    private var pickFolder = false
    private var folderPaths = "[]"
    private var wifiLock: WifiManager.WifiLock? = null
    private var pendingFileCallback: ValueCallback<Array<Uri>>? = null
    private var visible = false
    private var transferring = false

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        val wifi = applicationContext.getSystemService(WIFI_SERVICE) as? WifiManager
        if (multicastLock == null) multicastLock = wifi?.createMulticastLock("sparkx-discovery")?.apply {
            setReferenceCounted(false)
            acquire()
        }
        // One server per process: Android may recreate the Activity at any time.
        if (handle == null) {
            handle = Mobile.startDefault(filesDir.absolutePath, Build.MODEL, 53317L, DeviceSink(applicationContext))
        }

        SparkXService.start(this)
        if (Build.VERSION.SDK_INT >= 33 &&
            checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS), REQUEST_NOTIFICATIONS)
        }

        web = WebView(this).apply {
            webViewClient = WebViewClient()
            webChromeClient = object : WebChromeClient() {
                override fun onShowFileChooser(
                    view: WebView?,
                    callback: ValueCallback<Array<Uri>>?,
                    params: FileChooserParams?
                ): Boolean {
                    pendingFileCallback?.onReceiveValue(null)
                    pendingFileCallback = callback
                    if (pickFolder) {
                        // WebView ignores <input webkitdirectory>, so choose the folder here.
                        pickFolder = false
                        startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT_TREE), REQUEST_FOLDER)
                        return true
                    }
                    return try {
                        startActivityForResult(
                            params?.createIntent() ?: Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                                type = "*/*"
                                putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true)
                            },
                            REQUEST_FILE
                        )
                        true
                    } catch (_: Exception) {
                        pendingFileCallback = null
                        false
                    }
                }
            }
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.cacheMode = WebSettings.LOAD_NO_CACHE
            addJavascriptInterface(AndroidBridge(), "Android")
            loadUrl("http://127.0.0.1:53317/")
        }
        setContentView(web)
    }

    override fun onResume() {
        super.onResume()
        visible = true
        val wifi = applicationContext.getSystemService(WIFI_SERVICE) as? WifiManager ?: return
        // Power save adds tens of milliseconds of latency and slows transfers.
        @Suppress("DEPRECATION")
        val mode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) WifiManager.WIFI_MODE_FULL_LOW_LATENCY
            else WifiManager.WIFI_MODE_FULL_HIGH_PERF
        wifiLock = wifi.createWifiLock(mode, "sparkx-transfer").apply { acquire() }
    }

    override fun onPause() {
        visible = false
        wifiLock?.let { if (it.isHeld) it.release() }
        wifiLock = null
        super.onPause()
    }

    fun chooseDirectory(kind: String) {
        pendingDirectory = kind
        startActivityForResult(
            Intent(Intent.ACTION_OPEN_DOCUMENT_TREE).addFlags(
                Intent.FLAG_GRANT_READ_URI_PERMISSION or
                    Intent.FLAG_GRANT_WRITE_URI_PERMISSION or
                    Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION
            ),
            REQUEST_DIRECTORY
        )
    }

    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == REQUEST_FILE) {
            val callback = pendingFileCallback
            pendingFileCallback = null
            callback?.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(resultCode, data))
            return
        }
        if (requestCode == REQUEST_FOLDER) {
            val callback = pendingFileCallback ?: return
            pendingFileCallback = null
            val tree = data?.data?.takeIf { resultCode == RESULT_OK }
            val root = tree?.let { DocumentFile.fromTreeUri(this, it) }
            if (root == null) {
                callback.onReceiveValue(null)
                return
            }
            // Listing a large folder is slow; keep it off the UI thread.
            Thread {
                val uris = mutableListOf<Uri>()
                val names = org.json.JSONArray()
                fun walk(dir: DocumentFile, prefix: String) {
                    for (f in dir.listFiles()) {
                        val path = "$prefix/${f.name}"
                        if (f.isDirectory) walk(f, path) else { uris.add(f.uri); names.put(path) }
                    }
                }
                walk(root, root.name ?: "folder")
                runOnUiThread {
                    folderPaths = names.toString()
                    callback.onReceiveValue(uris.toTypedArray())
                }
            }.start()
            return
        }
        if (requestCode != REQUEST_DIRECTORY || resultCode != RESULT_OK) return
        val uri = data?.data ?: return
        val kind = pendingDirectory ?: return
        contentResolver.takePersistableUriPermission(
            uri,
            Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION
        )
        getPreferences(MODE_PRIVATE).edit().putString(uriKey(kind), uri.toString()).apply()
        val name = DocumentFile.fromTreeUri(this, uri)?.name ?: "Selected folder"
        val js = "window.onAndroidDirectorySelected(${quote(kind)}, ${quote(name)})"
        web?.evaluateJavascript(js, null)
        pendingDirectory = null
    }

    fun directoryName(kind: String): String {
        val uri = savedUri(kind) ?: return "App storage"
        return DocumentFile.fromTreeUri(this, uri)?.name ?: "App storage"
    }

    /** Opens received files directly in the user's folder; no cache copy. */
    private class DeviceSink(private val context: Context) : FileSink {
        private val prefs get() = context.getSharedPreferences("MainActivity", Context.MODE_PRIVATE)
        private val contentResolver get() = context.contentResolver
        private fun savedUri(kind: String): Uri? = prefs.getString("directory_$kind", null)?.let(Uri::parse)

        override fun open(relPath: String): FileOut {
            val parts = relPath.split('/').filter { it.isNotEmpty() && it != "." && it != ".." }
            val name = parts.lastOrNull() ?: "unnamed"
            val media = prefs.getBoolean("media_save", false) &&
                name.substringAfterLast('.').lowercase() in MEDIA_EXTENSIONS
            val tree = (if (media) savedUri("media") else null) ?: savedUri("save")
            return when {
                tree != null -> openInTree(tree, parts.dropLast(1), name)
                Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q -> openInDownloads(parts.dropLast(1), name)
                else -> openInAppFiles(parts.dropLast(1), name)
            }
        }

        private fun openInTree(tree: Uri, dirs: List<String>, name: String): FileOut {
            // Files are saved concurrently; only one may create a missing folder.
            val dir = synchronized(this) {
                var d = DocumentFile.fromTreeUri(context, tree) ?: error("folder unavailable")
                for (part in dirs) {
                    d = d.findFile(part)?.takeIf { it.isDirectory } ?: d.createDirectory(part)
                        ?: error("cannot create folder $part")
                }
                d
            }
            val target = dir.createFile("application/octet-stream", name) ?: error("cannot create file")
            val stream = contentResolver.openOutputStream(target.uri) ?: error("cannot open file")
            val folder = directoryNameOf(tree)
            return StreamOut(stream, { (listOf(folder) + dirs + (target.name ?: name)).joinToString("/") }, { target.delete() })
        }

        @androidx.annotation.RequiresApi(Build.VERSION_CODES.Q)
        private fun openInDownloads(dirs: List<String>, name: String): FileOut {
            val folder = (listOf(Environment.DIRECTORY_DOWNLOADS, "SparkX") + dirs).joinToString("/")
            // IS_PENDING keeps the file hidden until every byte has arrived.
            val values = ContentValues().apply {
                put(MediaStore.MediaColumns.DISPLAY_NAME, name)
                put(MediaStore.MediaColumns.RELATIVE_PATH, folder)
                put(MediaStore.MediaColumns.IS_PENDING, 1)
            }
            val uri = contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                ?: error("cannot create Downloads file")
            val stream = contentResolver.openOutputStream(uri) ?: error("cannot open file")
            return StreamOut(stream, {
                contentResolver.update(uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
                "$folder/$name"
            }, { contentResolver.delete(uri, null, null) })
        }

        private fun openInAppFiles(dirs: List<String>, name: String): FileOut {
            val dir = File(context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS), (listOf("SparkX") + dirs).joinToString("/"))
            dir.mkdirs()
            val file = File(dir, name)
            return StreamOut(file.outputStream(), { file.absolutePath }, { file.delete() })
        }

        private fun directoryNameOf(uri: Uri): String = DocumentFile.fromTreeUri(context, uri)?.name ?: "Selected folder"
    }

    private class StreamOut(
        private val stream: OutputStream,
        private val publish: () -> String,
        private val discard: () -> Unit
    ) : FileOut {
        override fun append(data: ByteArray) = stream.write(data)
        override fun commit(): String {
            stream.close()
            return publish()
        }
        override fun abort() {
            runCatching { stream.close() }
            runCatching { discard() }
        }
    }

    private fun savedUri(kind: String): Uri? = getPreferences(MODE_PRIVATE).getString(uriKey(kind), null)?.let(Uri::parse)
    private fun uriKey(kind: String) = "directory_$kind"
    private fun quote(value: String) = org.json.JSONObject.quote(value)

    inner class AndroidBridge {
        @JavascriptInterface fun chooseDirectory(kind: String) = runOnUiThread { this@MainActivity.chooseDirectory(kind) }
        @JavascriptInterface fun getDirectoryName(kind: String): String = directoryName(kind)
        @JavascriptInterface fun copyText(text: String) = runOnUiThread {
            val clipboard = getSystemService(CLIPBOARD_SERVICE) as android.content.ClipboardManager
            clipboard.setPrimaryClip(android.content.ClipData.newPlainText("SparkX", text))
        }
        @JavascriptInterface fun readClipboard(): String {
            val clipboard = getSystemService(CLIPBOARD_SERVICE) as android.content.ClipboardManager
            return clipboard.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(this@MainActivity)?.toString() ?: ""
        }
        @JavascriptInterface fun setTransferActive(active: Boolean) = runOnUiThread {
            if (active != transferring) {
                transferring = active
                SparkXService.start(applicationContext, active)
            }
        }
        @JavascriptInterface fun notifyRequest(from: String) = runOnUiThread {
            if (!visible) SparkXService.notifyRequest(applicationContext, from)
        }
        @JavascriptInterface fun pickFolderNext() { pickFolder = true }
        @JavascriptInterface fun getFolderPaths(): String = folderPaths
        @JavascriptInterface fun setMediaSave(on: Boolean) {
            getPreferences(MODE_PRIVATE).edit().putBoolean("media_save", on).apply()
        }
    }

    // Back goes up one level inside the page. From the home screen it leaves the
    // app running instead of closing it.
    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        val page = web ?: return moveToBack()
        page.evaluateJavascript("window.sparkx ? window.sparkx.goBack() : false") { handled ->
            if (handled != "true") moveToBack()
        }
    }

    private fun moveToBack() {
        moveTaskToBack(true)
    }

    override fun onDestroy() {
        web?.destroy()
        super.onDestroy()
    }

    companion object {
        private var handle: Handle? = null
        private var multicastLock: WifiManager.MulticastLock? = null
        private const val REQUEST_DIRECTORY = 1001
        private const val REQUEST_FILE = 1002
        private const val REQUEST_FOLDER = 1003
        private const val REQUEST_NOTIFICATIONS = 1004
        private val MEDIA_EXTENSIONS = setOf("png", "jpg", "jpeg", "gif", "webp", "bmp", "mp4", "mkv", "mov", "avi", "webm", "mp3", "wav", "flac", "aac", "ogg")
    }
}
