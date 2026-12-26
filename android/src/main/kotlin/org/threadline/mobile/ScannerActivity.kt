@file:Suppress("DEPRECATION")

package org.threadline.mobile

import android.app.Activity
import android.content.Intent
import android.graphics.Color
import android.graphics.ImageFormat
import android.hardware.Camera
import android.os.Bundle
import android.view.*
import android.widget.*
import com.google.zxing.BinaryBitmap
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import java.util.concurrent.Executors

// No image is stored or sent. Request only one frame at a time.
class ScannerActivity : Activity(), SurfaceHolder.Callback {
    private lateinit var preview: SurfaceView
    private var camera: Camera? = null
    private val decoder = Executors.newSingleThreadExecutor()
    private var active = false

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        preview = SurfaceView(this)
        preview.holder.addCallback(this)
        val frame = FrameLayout(this)
        frame.setBackgroundColor(Color.BLACK)
        frame.addView(preview)
        val caption =
            TextView(this).apply {
                text = "将配对二维码放在画面中央"
                textSize = 17f
                setTextColor(Color.WHITE)
                gravity = Gravity.CENTER
                setBackgroundColor(0x99000000.toInt())
                val pad = (resources.displayMetrics.density * 20).toInt()
                setPadding(pad, pad, pad, pad * 3)
                setOnClickListener { finish() }
            }
        frame.addView(caption, FrameLayout.LayoutParams(-1, -2, Gravity.BOTTOM))
        setContentView(frame)
    }

    override fun onResume() {
        super.onResume()
        active = true
        start()
    }

    override fun onPause() {
        active = false
        release()
        super.onPause()
    }

    override fun onDestroy() {
        decoder.shutdownNow()
        super.onDestroy()
    }

    override fun surfaceCreated(holder: SurfaceHolder) = start()

    override fun surfaceChanged(holder: SurfaceHolder, format: Int, w: Int, h: Int) {}

    override fun surfaceDestroyed(holder: SurfaceHolder) = release()

    private fun release() {
        val current = camera ?: return
        camera = null
        runCatching { current.stopPreview() }
        current.release()
    }

    private fun start() {
        if (!active || camera != null || !preview.holder.surface.isValid) return
        try {
            val info = Camera.CameraInfo()
            val index =
                (0 until Camera.getNumberOfCameras()).first {
                    Camera.getCameraInfo(it, info)
                    info.facing == Camera.CameraInfo.CAMERA_FACING_BACK
                }
            val current = Camera.open(index)
            camera = current
            val params = current.parameters
            val size =
                params.supportedPreviewSizes.minBy {
                    kotlin.math.abs(it.width * it.height - 1280 * 720)
                }
            params.setPreviewSize(size.width, size.height)
            params.previewFormat = ImageFormat.NV21
            if (Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE in params.supportedFocusModes)
                params.focusMode = Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE
            current.parameters = params
            val angle = (info.orientation - windowManager.defaultDisplay.rotation * 90 + 360) % 360
            current.setDisplayOrientation(angle)
            val ratio =
                if (angle % 180 == 0) size.width.toFloat() / size.height
                else size.height.toFloat() / size.width
            val width = minOf(preview.width, (preview.height * ratio).toInt())
            if (width > 0)
                preview.layoutParams =
                    FrameLayout.LayoutParams(width, (width / ratio).toInt(), Gravity.CENTER)
            current.setPreviewDisplay(preview.holder)
            current.startPreview()
            next(current, size)
        } catch (_: Exception) {
            unavailable()
        }
    }

    private fun unavailable() {
        Toast.makeText(this, "相机暂不可用，请粘贴配对链接", Toast.LENGTH_LONG).show()
        finish()
    }

    private fun next(current: Camera, size: Camera.Size) {
        if (camera !== current || isFinishing) return
        try {
            current.setOneShotPreviewCallback { bytes, _ ->
                if (camera !== current) return@setOneShotPreviewCallback
                decoder.execute {
                    val value =
                        runCatching {
                                val y =
                                    PlanarYUVLuminanceSource(
                                        bytes,
                                        size.width,
                                        size.height,
                                        0,
                                        0,
                                        size.width,
                                        size.height,
                                        false,
                                    )
                                QRCodeReader().decode(BinaryBitmap(HybridBinarizer(y))).text
                            }
                            .getOrNull()
                    runOnUiThread {
                        if (camera !== current || isFinishing) return@runOnUiThread
                        if (value == null) next(current, size)
                        else {
                            setResult(RESULT_OK, Intent().putExtra("invite", value))
                            finish()
                        }
                    }
                }
            }
        } catch (_: Exception) {
            unavailable()
        }
    }
}
