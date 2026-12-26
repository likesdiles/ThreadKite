package org.threadline.mobile

import android.app.PendingIntent
import android.appwidget.*
import android.content.*
import android.widget.RemoteViews

class StatusWidget : AppWidgetProvider() {
    override fun onUpdate(context: Context, manager: AppWidgetManager, ids: IntArray) =
        refresh(context)

    companion object {
        fun installed(context: Context) =
            AppWidgetManager.getInstance(context)
                ?.getAppWidgetIds(ComponentName(context, StatusWidget::class.java))
                ?.isNotEmpty() == true

        fun refresh(context: Context) {
            val manager = AppWidgetManager.getInstance(context) ?: return
            val component = ComponentName(context, StatusWidget::class.java)
            if (manager.getAppWidgetIds(component).isEmpty()) return
            val enabled = Stations(context).enabled()
            val live =
                enabled
                    .map { Profile(context, it).prefs }
                    .filter {
                        it.getString("connection", "").orEmpty().startsWith("已连接") &&
                            System.currentTimeMillis() - it.getLong("last", 0) in 0L..45000L
                    }
            val waiting = live.sumOf { it.getInt("pending", 0) }
            val running = live.sumOf { it.getInt("running", 0) }
            val view = RemoteViews(context.packageName, R.layout.status_widget)
            view.setTextViewText(
                R.id.counts,
                if (live.isEmpty()) "暂无在线电脑"
                else "运行 $running · 待处理 $waiting · 在线 ${live.size}/${enabled.size}",
            )
            val intent = Intent(context, MainActivity::class.java).setAction("settings")
            view.setOnClickPendingIntent(
                R.id.widget,
                PendingIntent.getActivity(context, 0, intent, PendingIntent.FLAG_IMMUTABLE),
            )
            manager.updateAppWidget(component, view)
        }
    }
}
