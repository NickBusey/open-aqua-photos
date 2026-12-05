package org.openaquaphotos.frame;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.RectF;
import android.view.View;

final class FramePhotoView extends View {
    private final Paint paint = new Paint(Paint.FILTER_BITMAP_FLAG);
    private final RectF bounds = new RectF();
    private Bitmap photo;
    private Bitmap backdrop;
    private boolean fill;

    FramePhotoView(Context context) {
        super(context);
    }

    Bitmap getPhoto() {
        return photo;
    }

    void setPhoto(Bitmap photo) {
        if (this.photo == photo) return;
        this.photo = photo;
        backdrop = null;
        invalidate();
    }

    void setFill(boolean fill) {
        this.fill = fill;
        invalidate();
    }

    @Override protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        if (photo == null || getWidth() == 0 || getHeight() == 0) return;
        boolean opposite = oppositeOrientation(getWidth(), getHeight(), photo.getWidth(), photo.getHeight());
        canvas.drawColor(Color.BLACK);
        if (opposite) {
            if (backdrop == null) backdrop = blur(photo);
            drawPhoto(canvas, backdrop, true);
            canvas.drawColor(0x29000000);
        }
        drawPhoto(canvas, photo, fill && !opposite);
    }

    static boolean coversScreen(boolean fill, int width, int height, int photoWidth, int photoHeight) {
        return fill && !oppositeOrientation(width, height, photoWidth, photoHeight);
    }

    static boolean oppositeOrientation(int width, int height, int photoWidth, int photoHeight) {
        return Integer.signum(width - height) * Integer.signum(photoWidth - photoHeight) < 0;
    }

    private void drawPhoto(Canvas canvas, Bitmap bitmap, boolean cover) {
        float horizontal = getWidth() / (float) bitmap.getWidth();
        float vertical = getHeight() / (float) bitmap.getHeight();
        float scale = cover ? Math.max(horizontal, vertical) : Math.min(horizontal, vertical);
        float width = bitmap.getWidth() * scale;
        float height = bitmap.getHeight() * scale;
        float left = (getWidth() - width) / 2;
        float top = (getHeight() - height) / 2;
        bounds.set(left, top, left + width, top + height);
        canvas.drawBitmap(bitmap, null, bounds, paint);
    }

    private static Bitmap blur(Bitmap photo) {
        // Blur a small copy so the work stays bounded even for full-resolution photos.
        float scale = Math.min(1f, 56f / Math.max(photo.getWidth(), photo.getHeight()));
        int width = Math.max(1, Math.round(photo.getWidth() * scale));
        int height = Math.max(1, Math.round(photo.getHeight() * scale));
        Bitmap sample = Bitmap.createScaledBitmap(photo, width, height, true);
        int[] source = new int[width * height];
        int[] blurred = new int[source.length];
        sample.getPixels(source, 0, width, 0, 0, width, height);
        final int radius = 4;
        final int area = (2 * radius + 1) * (2 * radius + 1);
        for (int y = 0; y < height; y++) {
            for (int x = 0; x < width; x++) {
                int red = 0;
                int green = 0;
                int blue = 0;
                for (int row = y - radius; row <= y + radius; row++) {
                    int offset = Math.max(0, Math.min(height - 1, row)) * width;
                    for (int column = x - radius; column <= x + radius; column++) {
                        int color = source[offset + Math.max(0, Math.min(width - 1, column))];
                        red += Color.red(color);
                        green += Color.green(color);
                        blue += Color.blue(color);
                    }
                }
                blurred[y * width + x] = Color.rgb(red / area, green / area, blue / area);
            }
        }
        return Bitmap.createBitmap(blurred, width, height, Bitmap.Config.ARGB_8888);
    }
}
