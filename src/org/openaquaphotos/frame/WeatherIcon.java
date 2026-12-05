package org.openaquaphotos.frame;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.view.View;

final class WeatherIcon extends View {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final int code;

    WeatherIcon(Context context, int code) {
        super(context);
        this.code = code;
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    @Override protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        canvas.save();
        float scale = Math.min(getWidth(), getHeight()) / 32f;
        canvas.translate((getWidth() - 32 * scale) / 2, (getHeight() - 32 * scale) / 2);
        canvas.scale(scale, scale);
        if (code == 0 || code == 1) {
            sun(canvas, 16, 16, 6);
        } else if (code == 45 || code == 48) {
            paint.setColor(0xffd5dfda);
            paint.setStrokeWidth(2);
            paint.setStrokeCap(Paint.Cap.ROUND);
            canvas.drawLine(6, 11, 24, 11, paint);
            canvas.drawLine(9, 16, 27, 16, paint);
            canvas.drawLine(5, 21, 22, 21, paint);
        } else if (code >= 0) {
            if (code == 2) sun(canvas, 12, 12, 4);
            cloud(canvas);
            if (code >= 95) {
                paint.setColor(0xffffcf78);
                Path lightning = new Path();
                lightning.moveTo(17, 16);
                lightning.lineTo(12, 24);
                lightning.lineTo(16, 24);
                lightning.lineTo(14, 30);
                lightning.lineTo(21, 21);
                lightning.lineTo(17, 21);
                lightning.close();
                canvas.drawPath(lightning, paint);
            } else if ((code >= 71 && code <= 77) || code == 85 || code == 86) {
                paint.setColor(0xffd9f4ff);
                for (int x = 10; x <= 22; x += 6) canvas.drawCircle(x, 24, 1.5f, paint);
            } else if (code >= 51) {
                paint.setColor(0xff8bdafa);
                paint.setStrokeWidth(1.8f);
                paint.setStrokeCap(Paint.Cap.ROUND);
                for (int x = 10; x <= 22; x += 6) canvas.drawLine(x, 21, x - 2, 26, paint);
            }
        }
        canvas.restore();
    }

    private void sun(Canvas canvas, float x, float y, float radius) {
        paint.setColor(0xffffcf78);
        canvas.drawCircle(x, y, radius, paint);
        paint.setStrokeWidth(1.4f);
        paint.setStrokeCap(Paint.Cap.ROUND);
        for (int ray = 0; ray < 8; ray++) {
            double angle = Math.PI * ray / 4;
            float dx = (float) Math.cos(angle);
            float dy = (float) Math.sin(angle);
            canvas.drawLine(x + dx * (radius + 2), y + dy * (radius + 2),
                    x + dx * (radius + 4), y + dy * (radius + 4), paint);
        }
    }

    private void cloud(Canvas canvas) {
        paint.setColor(0xffd5dfda);
        canvas.drawRoundRect(6, 12, 27, 20, 4, 4, paint);
        canvas.drawCircle(17, 12, 6, paint);
        canvas.drawCircle(23, 14, 4, paint);
    }
}
