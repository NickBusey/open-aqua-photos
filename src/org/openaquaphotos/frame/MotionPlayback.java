package org.openaquaphotos.frame;

import android.content.Context;
import android.graphics.Matrix;
import android.graphics.SurfaceTexture;
import android.media.MediaPlayer;
import android.util.Log;
import android.view.Surface;
import android.view.TextureView;
import java.io.IOException;

final class MotionPlayback extends TextureView implements TextureView.SurfaceTextureListener {
    private LivePhoto clip;
    private MediaPlayer player;
    private boolean fill;
    private int videoWidth;
    private int videoHeight;

    MotionPlayback(Context context) {
        super(context);
        setOpaque(false);
        setAlpha(0f);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
        setSurfaceTextureListener(this);
    }

    void show(LivePhoto motion) {
        stop();
        clip = motion;
        if (clip != null && isAvailable()) prepare(getSurfaceTexture());
    }

    void stop() {
        clip = null;
        setAlpha(0f);
        if (player != null) {
            player.release();
            player = null;
        }
        videoWidth = 0;
        videoHeight = 0;
    }

    void setFill(boolean fill) {
        this.fill = fill;
        updateTransform();
    }

    private void prepare(SurfaceTexture texture) {
        player = new MediaPlayer();
        Surface surface = new Surface(texture);
        try {
            clip.setSource(player);
            player.setSurface(surface);
            player.setVolume(0f, 0f);
            player.setLooping(true);
            player.setOnVideoSizeChangedListener((source, width, height) -> {
                if (player == source) {
                    videoWidth = width;
                    videoHeight = height;
                    updateTransform();
                }
            });
            player.setOnPreparedListener(source -> {
                if (player == source) source.start();
            });
            player.setOnInfoListener((source, what, extra) -> {
                if (player == source && what == MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START) {
                    setAlpha(1f);
                }
                return false;
            });
            player.setOnErrorListener((source, what, extra) -> {
                if (player == source) {
                    Log.w("AquaLivePhoto", "Could not play motion clip (" + what + ", " + extra + ")");
                    stop();
                }
                return true;
            });
            player.prepareAsync();
        } catch (IOException | RuntimeException error) {
            Log.w("AquaLivePhoto", "Could not open motion clip: " + error.getClass().getSimpleName());
            stop();
        } finally {
            surface.release();
        }
    }

    private void updateTransform() {
        int width = getWidth();
        int height = getHeight();
        if (clip == null || videoWidth <= 0 || videoHeight <= 0 || width <= 0 || height <= 0) return;
        int rotation = clip.correctionFor(videoWidth, videoHeight);
        int displayWidth = rotation == 0 ? videoWidth : videoHeight;
        int displayHeight = rotation == 0 ? videoHeight : videoWidth;
        float horizontal = width / (float) displayWidth;
        float vertical = height / (float) displayHeight;
        float scale = FramePhotoView.coversScreen(fill, width, height, displayWidth, displayHeight)
                ? Math.max(horizontal, vertical) : Math.min(horizontal, vertical);
        Matrix transform = new Matrix();
        float centerX = width / 2f;
        float centerY = height / 2f;
        transform.setScale(videoWidth * scale / width, videoHeight * scale / height, centerX, centerY);
        transform.postRotate(rotation, centerX, centerY);
        setTransform(transform);
    }

    @Override public void onSurfaceTextureAvailable(SurfaceTexture texture, int width, int height) {
        if (clip != null) prepare(texture);
    }

    @Override public void onSurfaceTextureSizeChanged(SurfaceTexture texture, int width, int height) {
        updateTransform();
    }

    @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture texture) {
        stop();
        return true;
    }

    @Override public void onSurfaceTextureUpdated(SurfaceTexture texture) {}
}
