package expo.modules.saves

import android.app.DownloadManager
import android.content.Context
import android.net.ConnectivityManager
import android.net.Uri
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

// The copies kept on this phone, one folder each in the app's own storage
// (removed with the app, never backed up: expo-secure-store's backup rules
// take the settings only):
//
//   saves/<id>/job.json   how far the download is (Job)
//   saves/<id>/meta.json  what the app needs to show and play it
//   saves/<id>/place.json where the person got to in it
//   saves/<id>/0.mkv      the film's file, or its parts 0.mp4, 1.mp4, ...
//
// Android's own download manager fetches them: it goes on with the app
// closed, waits for Wi-Fi, shows the notification and tries again after a
// lost connection. One download at a time over all copies: the media
// service makes a converted copy's parts in order, and jumping between
// them would start its ffmpeg over each time.
object Saves {
  private val lock = Any()
  private val safe = Regex("^[A-Za-z0-9._-]+$")

  /** `next`: the part being fetched (or, done, how many there are). */
  private class Job(val dir: File, val json: JSONObject) {
    val title: String get() = json.getString("title")
    val url: String get() = json.getString("url")
    val parts: Int get() = json.getInt("parts")
    val ext: String get() = json.getString("ext")
    val added: Long get() = json.getLong("added")
    var state: String by Field("state")
    var reason: String by Field("reason")
    var next: Int by Field("next")
    var tries: Int by Field("tries")
    var download: Long
      get() = json.getLong("download")
      set(v) { json.put("download", v) }

    fun file(n: Int) = File(dir, "$n.$ext")
    /** Where Android puts part n while it comes in. */
    fun coming(n: Int) = File(dir, "$n.$ext.part")
    fun save() = writeWhole(File(dir, "job.json"), json.toString())

    @Suppress("UNCHECKED_CAST")
    private class Field<T : Any>(val key: String) {
      operator fun getValue(j: Job, p: kotlin.reflect.KProperty<*>): T = j.json.get(key) as T
      operator fun setValue(j: Job, p: kotlin.reflect.KProperty<*>, v: T) { j.json.put(key, v) }
    }
  }

  private fun root(c: Context) = File(c.getExternalFilesDir(null) ?: throw IOException("This phone's storage can't be read"), "saves")
  private fun dir(c: Context, id: String): File {
    require(safe.matches(id) && id != "." && id != "..") { "not a copy's name" }
    return File(root(c), id)
  }
  private fun manager(c: Context) = c.getSystemService(Context.DOWNLOAD_SERVICE) as DownloadManager
  private fun prefs(c: Context) = c.getSharedPreferences("saves", Context.MODE_PRIVATE)

  /** Written whole or not at all, however the app ends. */
  private fun writeWhole(f: File, text: String) {
    val tmp = File(f.path + ".new")
    tmp.writeText(text)
    if (!tmp.renameTo(f)) throw IOException("${f.name} couldn't be written")
  }

  private fun jobs(c: Context): List<Job> = (root(c).listFiles() ?: emptyArray()).mapNotNull { d ->
    try { Job(d, JSONObject(File(d, "job.json").readText())) } catch (e: Exception) { null }
  }.sortedBy { it.added }

  // ---------------------------------------------------------------- the queue

  /** Looks at the download under way and starts the next one when it is
   * over. Safe to call at any time, from anywhere. */
  fun settle(c: Context) = synchronized(lock) {
    val all = jobs(c)
    all.filter { it.state == RUNNING }.forEach { look(c, it) }
    if (all.none { it.state == RUNNING }) all.firstOrNull { it.state == QUEUED }?.let { enqueue(c, it) }
  }

  private fun look(c: Context, j: Job) {
    var ended = Ended.GONE
    var code = 0
    manager(c).query(DownloadManager.Query().setFilterById(j.download))?.use { q ->
      if (!q.moveToFirst()) return@use
      val reason = q.getInt(q.getColumnIndexOrThrow(DownloadManager.COLUMN_REASON))
      ended = when (q.getInt(q.getColumnIndexOrThrow(DownloadManager.COLUMN_STATUS))) {
        DownloadManager.STATUS_SUCCESSFUL -> if (j.coming(j.next).renameTo(j.file(j.next))) Ended.OK else Ended.OTHER
        DownloadManager.STATUS_FAILED -> when (reason) {
          DownloadManager.ERROR_INSUFFICIENT_SPACE, DownloadManager.ERROR_DEVICE_NOT_FOUND -> Ended.SPACE
          in 400..599 -> { code = reason; Ended.HTTP }
          else -> Ended.OTHER
        }
        else -> return // still at it
      }
    }
    // Off Android's list in every case: it deletes the files of finished
    // downloads by itself after a week or so, under the name it knows. The
    // part is there by its own name, also when the app ended right here.
    if (j.file(j.next).exists()) ended = Ended.OK
    manager(c).remove(j.download)
    val s = step(j.parts, j.next, j.tries, ended, code)
    j.state = s.state; j.next = s.next; j.tries = s.tries; j.reason = s.reason
    j.save()
  }

  private fun enqueue(c: Context, j: Job) {
    val target = j.coming(j.next)
    target.delete() // a leftover would make Android pick another name
    j.file(j.next).delete()
    val many = j.parts > 1
    val r = DownloadManager.Request(Uri.parse(j.url.replace("{n}", j.next.toString())))
      .setTitle(j.title)
      .setDescription(if (many) "Saving offline, part ${j.next + 1} of ${j.parts}" else "Saving offline")
      .setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE)
      .setAllowedOverMetered(mobileData(c))
      .setAllowedOverRoaming(false)
      .setDestinationUri(Uri.fromFile(target))
    j.json.optJSONObject("headers")?.let { h -> h.keys().forEach { r.addRequestHeader(it, h.getString(it)) } }
    j.download = manager(c).enqueue(r)
    j.state = RUNNING
    j.save()
  }

  // ---------------------------------------------------------------- calls from JS

  fun start(c: Context, id: String, title: String, url: String, parts: Int, ext: String, headers: Map<String, String>, meta: String) {
    synchronized(lock) {
      require(safe.matches(ext)) { "not a file's ending" }
      remove(c, id)
      val d = dir(c, id)
      if (!d.mkdirs()) throw IOException("This phone's storage can't be written")
      writeWhole(File(d, "meta.json"), meta)
      Job(d, JSONObject().put("title", title).put("url", url).put("parts", parts).put("ext", ext).put("headers", JSONObject(headers))
        .put("added", System.currentTimeMillis()).put("state", QUEUED).put("reason", "").put("next", 0).put("tries", 0)
        .put("download", -1L)).save()
    }
    settle(c)
  }

  /** Goes on where it was: after a failure, or on a fresh address. */
  fun resume(c: Context, id: String, url: String?, headers: Map<String, String>?) {
    synchronized(lock) {
      val j = jobs(c).firstOrNull { it.dir.name == id } ?: return
      if (j.state != FAILED && j.state != EXPIRED) return
      if (url != null) j.json.put("url", url).put("headers", JSONObject(headers ?: emptyMap<String, String>()))
      j.state = QUEUED; j.reason = ""; j.tries = 0
      j.save()
    }
    settle(c)
  }

  /** The server won't give the rest of an expired one. */
  fun fail(c: Context, id: String, reason: String) = synchronized(lock) {
    jobs(c).firstOrNull { it.dir.name == id && it.state == EXPIRED }?.let { it.state = FAILED; it.reason = reason; it.save() }
  }

  fun remove(c: Context, id: String) {
    synchronized(lock) {
      val d = dir(c, id)
      jobs(c).firstOrNull { it.dir.name == id }?.let { if (it.state == RUNNING) manager(c).remove(it.download) }
      d.deleteRecursively()
    }
    settle(c)
  }

  fun list(c: Context): List<Map<String, Any?>> {
    settle(c)
    return synchronized(lock) {
      jobs(c).map { j ->
        var now = 0L
        var waiting = ""
        if (j.state == RUNNING) manager(c).query(DownloadManager.Query().setFilterById(j.download))?.use { q ->
          if (!q.moveToFirst()) return@use
          now = maxOf(0L, q.getLong(q.getColumnIndexOrThrow(DownloadManager.COLUMN_BYTES_DOWNLOADED_SO_FAR)))
          val status = q.getInt(q.getColumnIndexOrThrow(DownloadManager.COLUMN_STATUS))
          // Why it waits, from the network itself: newer Androids don't
          // start a download before its kind of network is there, and leave
          // it "pending" without a reason.
          if (status == DownloadManager.STATUS_PAUSED || status == DownloadManager.STATUS_PENDING) {
            val net = c.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
            waiting = when {
              net.activeNetwork == null -> "network"
              net.isActiveNetworkMetered && !mobileData(c) -> "wifi"
              status == DownloadManager.STATUS_PAUSED -> "retry"
              else -> ""
            }
          }
        }
        val done = (0 until j.next).map { j.file(it) }
        mapOf(
          "id" to j.dir.name, "state" to j.state, "reason" to j.reason, "waiting" to waiting, "parts" to j.parts, "next" to j.next,
          "bytes" to (done.sumOf { it.length() } + now).toDouble(), "files" to done.map { it.path }, "path" to j.dir.path,
          // The files that are here whole.
          "names" to (j.dir.list() ?: emptyArray()).filterNot { it.endsWith(".new") || it.endsWith(".part") }.sorted(),
          "meta" to read(j.dir, "meta.json"), "place" to read(j.dir, "place.json"),
        )
      }
    }
  }

  private fun read(d: File, name: String): String? = try { File(d, name).readText() } catch (e: IOException) { null }

  fun write(c: Context, id: String, name: String, text: String) = synchronized(lock) {
    require(safe.matches(name)) { "not a file's name" }
    // A copy removed meanwhile (its player still closing) stays removed.
    dir(c, id).let { if (it.isDirectory) writeWhole(File(it, name), text) }
  }

  /** A small file beside the film (a subtitle, a picture). */
  fun fetch(c: Context, id: String, name: String, url: String, headers: Map<String, String>) {
    require(safe.matches(name)) { "not a file's name" }
    val con = URL(url).openConnection() as HttpURLConnection
    try {
      con.connectTimeout = 20_000
      con.readTimeout = 120_000 // a subtitle inside a big film takes a while to read out
      headers.forEach { (k, v) -> con.setRequestProperty(k, v) }
      if (con.responseCode != 200) throw IOException("HTTP ${con.responseCode}")
      val f = File(dir(c, id), name)
      val tmp = File(f.path + ".new")
      con.inputStream.use { i -> tmp.outputStream().use { i.copyTo(it) } }
      if (!tmp.renameTo(f)) throw IOException("$name couldn't be written")
    } finally {
      con.disconnect()
    }
  }

  fun free(c: Context): Double = (c.getExternalFilesDir(null)?.usableSpace ?: 0L).toDouble()

  fun mobileData(c: Context) = prefs(c).getBoolean("mobile", false)

  /** The download under way is asked for again, on the new terms. */
  fun setMobileData(c: Context, on: Boolean) {
    synchronized(lock) {
      prefs(c).edit().putBoolean("mobile", on).commit()
      jobs(c).filter { it.state == RUNNING }.forEach {
        look(c, it)
        if (it.state == RUNNING) { manager(c).remove(it.download); it.state = QUEUED; it.save() }
      }
    }
    settle(c)
  }
}
