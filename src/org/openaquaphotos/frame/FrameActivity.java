package org.openaquaphotos.frame;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.Dialog;
import android.app.TimePickerDialog;
import android.content.ActivityNotFoundException;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.graphics.PixelFormat;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.media.AudioAttributes;
import android.media.MediaPlayer;
import android.os.Build;
import android.os.Bundle;
import android.os.Environment;
import android.os.FileObserver;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.text.InputFilter;
import android.text.InputType;
import android.text.format.DateFormat;
import android.util.Log;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.VelocityTracker;
import android.view.View;
import android.view.ViewConfiguration;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageButton;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.SeekBar;
import android.widget.TextClock;
import android.widget.TextView;
import java.io.File;
import java.io.IOException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import org.json.JSONException;
import org.json.JSONObject;

public final class FrameActivity extends Activity {
    private static final int STORAGE_REQUEST = 1;
    private static final long RESCAN_INTERVAL = 15000L;
    private static final long CONTROLS_TIMEOUT = 10_000L;
    private static final String AUTO_SHRINK_INFO = "auto_shrink_info";
    private static final long WAKE_DURATION = 5 * 60 * 1000L;
    private static final String UPDATE_SETTINGS = "org.openaquaphotos.frame.action.UPDATE_SETTINGS";
    private static final String CONTROL = "org.openaquaphotos.frame.action.CONTROL";
    private static final int[] DELAYS = {5, 10, 15, 30, 60, 300, 900, 3600, 86400};
    private static final String[] DELAY_LABELS = {
            "5 seconds", "10 seconds", "15 seconds", "30 seconds", "1 minute",
            "5 minutes", "15 minutes", "1 hour", "24 hours"
    };
    private static final int PAPER = 0xfff1f2e9;
    private static final int MUTED = 0xffb6c3b7;
    private static final int ACCENT = 0xffd7e5cc;
    private static final int BACKGROUND = 0xff101613;

    private final Handler handler = new Handler(Looper.getMainLooper());
    private final ExecutorService scanWorker = Executors.newSingleThreadExecutor();
    private final ExecutorService photoWorker = Executors.newSingleThreadExecutor();
    private final ExecutorService prefetchWorker = Executors.newSingleThreadExecutor();
    private final PhotoCache cache = new PhotoCache();
    private Future<?> loadingPhoto;
    private Future<?> prefetching;
    private int pendingIndex;
    private final Runnable advance = () -> move(1);
    private final Runnable rescan = () -> scan(false);
    private final Runnable scheduleTick = () -> updateSchedule(false);
    private final Runnable hideControls = () -> setControlsVisible(false);
    private SharedPreferences prefs;
    private RecentPhotos recentPhotos;
    private List<File> newPhotos = Collections.emptyList();
    private Button newPhotosButton;
    private RecentPhotosPanel recentPanel;
    private HomeAssistantPanel dashboard;
    private FrameLayout root;
    private FileObserver albumObserver;
    private File watchedFolder;
    private MediaPlayer bell;
    private boolean bellPending;
    private FramePhotoView image;
    private FramePhotoView previousImage;
    private MotionPlayback motion;
    private LivePhoto displayedMotion;
    private LinearLayout clock;
    private PhotoInfoOverlay photoInfo;
    private FrameWeather weather;
    private DisplayBrightness brightness;
    private Dialog sleepCover;
    private int displayPhase = -1;
    private long wakeUntil;
    private boolean swallowTouch;
    private LinearLayout empty;
    private LinearLayout controls;
    private TextView status;
    private TextView emptyMessage;
    private ImageButton playButton;
    private WindowManager overlayWindows;
    private Button wifiReturnButton;
    private List<File> photos = Collections.emptyList();
    private int photosOrder = -1;
    private int index;
    private int scanId;
    private int loadId;
    private boolean paused;
    private boolean active;
    private boolean displayed;
    private boolean loading;
    private boolean sleeping;
    // Home Assistant can turn the screen off until it turns it back on or someone taps the frame.
    private long screenOffSince;
    private float swipeStartX;
    private float swipeStartY;
    private boolean swiping;
    private boolean pullingDown;
    private VelocityTracker swipeVelocity;
    private final BroadcastReceiver settingsReceiver = new BroadcastReceiver() {
        @Override public void onReceive(Context context, Intent intent) {
            if (!isOrderedBroadcast()) return;
            if (CONTROL.equals(intent.getAction())) {
                // Only the slideshow on screen answers. With none, the frame manager reports it closed.
                if (!active) return;
                try {
                    control(intent.getStringExtra("screen"), intent.getStringExtra("playback"));
                    setResultCode(RESULT_OK);
                } catch (IllegalArgumentException error) {
                    setResultCode(1);
                    setResultData(error.getMessage());
                }
                return;
            }
            if (!UPDATE_SETTINGS.equals(intent.getAction())) return;
            try {
                String payload = intent.getStringExtra("settings");
                if (payload == null) throw new IllegalArgumentException("Missing slideshow settings.");
                updateSettings(new JSONObject(payload));
                setResultCode(RESULT_OK);
            } catch (JSONException | IllegalArgumentException | IOException error) {
                setResultCode(1);
                setResultData(error instanceof IllegalArgumentException
                        ? error.getMessage() : "Could not save slideshow settings.");
            }
        }
    };

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        prefs = getSharedPreferences("frame", MODE_PRIVATE);
        recentPhotos = new RecentPhotos(getSharedPreferences("recent-photos", MODE_PRIVATE));
        paused = prefs.getBoolean("paused", false);
        brightness = new DisplayBrightness(this, getWindow());
        overlayWindows = (WindowManager) getApplicationContext().getSystemService(WINDOW_SERVICE);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        setContentView(buildScreen());
        weather = new FrameWeather(handler, forecast -> {
            photoInfo.setWeather(forecast);
            rememberLocation(forecast);
        });
        IntentFilter commands = new IntentFilter(UPDATE_SETTINGS);
        commands.addAction(CONTROL);
        registerReceiver(settingsReceiver, commands, android.Manifest.permission.DUMP, null);
        prefs.edit().putBoolean("screen_asleep", false).apply();
        enterFullScreen();
    }

    @Override public void onResume() {
        super.onResume();
        removeWifiReturnButton();
        active = true;
        updateWeather();
        applyBrightness();
        resumeMotion();
        scheduleSlide();
        scan(true);
    }

    @Override public void onPause() {
        active = false;
        setSleeping(false);
        closeDashboard();
        setControlsVisible(false);
        updateWeather();
        handler.removeCallbacks(scheduleTick);
        displayPhase = -1;
        brightness.stop();
        prefs.edit().putBoolean("screen_asleep", false).apply();
        stopAlbumObserver();
        stopBell();
        invalidateWork();
        super.onPause();
    }

    @Override public void onDestroy() {
        removeWifiReturnButton();
        unregisterReceiver(settingsReceiver);
        weather.close();
        if (recentPanel != null) recentPanel.dismiss();
        invalidateWork();
        scanWorker.shutdownNow();
        photoWorker.shutdownNow();
        prefetchWorker.shutdownNow();
        super.onDestroy();
    }

    private void invalidateWork() {
        scanId++;
        cancelPhotoWork();
        motion.stop();
        handler.removeCallbacks(advance);
        handler.removeCallbacks(rescan);
    }

    @Override public boolean dispatchTouchEvent(MotionEvent event) {
        int action = event.getActionMasked();
        if (action == MotionEvent.ACTION_DOWN) {
            // A touch while the screen is off wakes it dimmed, and each touch keeps it awake.
            long now = System.currentTimeMillis();
            if (sleeping || now < wakeUntil) wakeUntil = now + WAKE_DURATION;
            if (sleeping) screenOffSince = 0;
            swallowTouch = sleeping;
            if (sleeping) applyBrightness();
        }
        boolean swallow = swallowTouch;
        if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) swallowTouch = false;
        if (swallow) return true;
        if (dashboard != null) return super.dispatchTouchEvent(event);
        return swipe(event) || super.dispatchTouchEvent(event);
    }

    // Lock the gesture to one direction before cancelling taps on the photo or its overlays.
    private boolean swipe(MotionEvent event) {
        int action = event.getActionMasked();
        if (action == MotionEvent.ACTION_DOWN) {
            swiping = false;
            pullingDown = false;
            swipeStartX = event.getRawX();
            swipeStartY = event.getRawY();
            if (swipeVelocity != null) swipeVelocity.recycle();
            swipeVelocity = VelocityTracker.obtain();
        }
        if (swipeVelocity == null) return false;
        swipeVelocity.addMovement(event);
        float dx = event.getRawX() - swipeStartX;
        float dy = event.getRawY() - swipeStartY;
        if (action == MotionEvent.ACTION_MOVE && !swiping && !pullingDown) {
            int slop = ViewConfiguration.get(this).getScaledTouchSlop();
            if (dy > slop && dy > Math.abs(dx) * 1.25f) {
                pullingDown = true;
            } else if (displayed && Math.abs(dx) > slop && Math.abs(dx) > Math.abs(dy)) {
                swiping = true;
                swipeStartX = event.getRawX();
                dx = 0;
            }
            if (swiping || pullingDown) {
                // Cancel the pending tap before taking over the gesture.
                MotionEvent cancel = MotionEvent.obtain(event);
                cancel.setAction(MotionEvent.ACTION_CANCEL);
                super.dispatchTouchEvent(cancel);
                cancel.recycle();
            }
        }
        if (pullingDown) {
            if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) {
                endSwipe();
                if (action == MotionEvent.ACTION_UP && dy >= dp(72) && dy > Math.abs(dx) * 1.25f) {
                    openDashboard();
                }
            }
            return true;
        }
        if (!swiping) {
            if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL) endSwipe();
            return false;
        }
        if (action == MotionEvent.ACTION_MOVE) {
            image.setTranslationX(dx);
            motion.setTranslationX(dx);
        } else if (action == MotionEvent.ACTION_UP) {
            swipeVelocity.computeCurrentVelocity(1000);
            float velocity = swipeVelocity.getXVelocity();
            boolean fling = Math.abs(velocity) > ViewConfiguration.get(this).getScaledMinimumFlingVelocity() * 4
                    && Math.signum(velocity) == Math.signum(dx);
            if (Math.abs(dx) > image.getWidth() / 5f || (fling && Math.abs(dx) > dp(24))) {
                move(dx < 0 ? 1 : -1);
            } else {
                resetSwipe();
            }
            endSwipe();
        } else if (action == MotionEvent.ACTION_CANCEL) {
            resetSwipe();
            endSwipe();
        }
        return true;
    }

    private void endSwipe() {
        pullingDown = false;
        swiping = false;
        if (swipeVelocity != null) swipeVelocity.recycle();
        swipeVelocity = null;
    }

    private void resetSwipe() {
        image.animate().translationX(0).setDuration(180).start();
        motion.animate().translationX(0).setDuration(180).start();
    }

    private void clearSwipeOffset() {
        image.setTranslationX(0);
        motion.animate().cancel();
        motion.setTranslationX(0);
    }

    @Override public void onWindowFocusChanged(boolean focus) {
        super.onWindowFocusChanged(focus);
        if (focus) enterFullScreen();
    }

    private void enterFullScreen() {
        enterFullScreen(getWindow().getDecorView());
    }

    private static void enterFullScreen(View decor) {
        decor.setSystemUiVisibility(View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                | View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                | View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
    }

    private View buildScreen() {
        root = new FrameLayout(this);
        root.setBackgroundColor(Color.BLACK);
        root.addOnLayoutChangeListener((view, left, top, right, bottom, oldLeft, oldTop, oldRight, oldBottom) -> {
            int width = right - left;
            int height = bottom - top;
            if (width > 0 && height > 0 && (width != oldRight - oldLeft || height != oldBottom - oldTop)) {
                prefs.edit().putInt("screen_width", width).putInt("screen_height", height).apply();
            }
        });
        previousImage = new FramePhotoView(this);
        root.addView(previousImage, new FrameLayout.LayoutParams(-1, -1));
        image = new FramePhotoView(this);
        image.setContentDescription("Current photo");
        image.setOnClickListener(v -> toggleControls());
        root.addView(image, new FrameLayout.LayoutParams(-1, -1));
        motion = new MotionPlayback(this);
        root.addView(motion, new FrameLayout.LayoutParams(-1, -1));
        applyScale();

        empty = new LinearLayout(this);
        empty.setOrientation(LinearLayout.VERTICAL);
        empty.setClickable(true);
        empty.setGravity(Gravity.CENTER);
        empty.setBackgroundColor(BACKGROUND);
        empty.setPadding(dp(32), dp(24), dp(32), dp(24));
        TextView title = label("Aqua Photos", 42, PAPER);
        title.setTypeface(Typeface.create("serif", Typeface.NORMAL));
        empty.addView(title);
        emptyMessage = label("", 17, MUTED);
        emptyMessage.setPadding(0, dp(12), 0, dp(24));
        empty.addView(emptyMessage);
        LinearLayout emptyButtons = new LinearLayout(this);
        emptyButtons.setGravity(Gravity.CENTER);
        emptyButtons.addView(button("Choose folder", this::chooseFolder, true));
        emptyButtons.addView(button("Refresh", () -> scan(true), false));
        empty.addView(emptyButtons);
        LinearLayout setup = new LinearLayout(this);
        setup.addView(button("Wi-Fi", this::openWifi, false));
        setup.addView(button("Settings", this::settings, false));
        empty.addView(setup);
        root.addView(empty, new FrameLayout.LayoutParams(-1, -1));
        updateEmpty();

        clock = new LinearLayout(this);
        clock.setOrientation(LinearLayout.VERTICAL);
        clock.setPadding(dp(16), dp(8), dp(16), dp(10));
        clock.setBackground(panel(0xca101613, 14));
        TextClock time = new TextClock(this);
        time.setTextColor(PAPER);
        time.setTextSize(34);
        clock.addView(time);
        TextClock date = new TextClock(this);
        date.setTextColor(MUTED);
        date.setTextSize(14);
        date.setFormat12Hour("EEE, MMM d");
        date.setFormat24Hour("EEE, MMM d");
        clock.addView(date);
        FrameLayout.LayoutParams clockPosition = new FrameLayout.LayoutParams(-2, -2,
                Gravity.BOTTOM | Gravity.START);
        clockPosition.setMargins(dp(24), 0, dp(24), dp(24));
        root.addView(clock, clockPosition);
        clock.setVisibility(View.GONE);

        photoInfo = new PhotoInfoOverlay(this);
        photoInfo.setClockOnly(prefs.getBoolean("info_clock_only", false));
        photoInfo.setOnClickListener(view -> {
            boolean clockOnly = !photoInfo.isClockOnly();
            photoInfo.setClockOnly(clockOnly);
            prefs.edit().putBoolean("info_clock_only", clockOnly).apply();
        });
        FrameLayout.LayoutParams infoPosition = new FrameLayout.LayoutParams(-2, -2,
                Gravity.BOTTOM | Gravity.RIGHT);
        infoPosition.setMargins(dp(16), 0, dp(20), dp(20));
        root.addView(photoInfo, infoPosition);
        photoInfo.setVisibility(View.GONE);

        controls = new LinearLayout(this);
        controls.setOrientation(LinearLayout.VERTICAL);
        controls.setGravity(Gravity.CENTER);
        controls.setPadding(dp(12), dp(8), dp(12), dp(10));
        controls.setBackground(panel(0xee18231f, 20));
        status = label("", 14, MUTED);
        status.setPadding(0, 0, 0, dp(4));
        controls.addView(status);
        LinearLayout row = new LinearLayout(this);
        row.setGravity(Gravity.CENTER);
        row.addView(playbackButton(R.drawable.ic_skip_previous, "Previous", () -> move(-1), false));
        playButton = playbackButton(R.drawable.ic_pause, "Pause", this::togglePlayback, true);
        row.addView(playButton);
        row.addView(playbackButton(R.drawable.ic_skip_next, "Next", () -> move(1), false));
        row.addView(button("Settings", this::settings, false));
        controls.addView(row);
        FrameLayout.LayoutParams dock = new FrameLayout.LayoutParams(-2, -2,
                Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        dock.setMargins(dp(12), 0, dp(12), dp(26));
        root.addView(controls, dock);
        controls.setVisibility(View.GONE);

        newPhotosButton = button("", this::showRecentPhotos, true);
        FrameLayout.LayoutParams notification = new FrameLayout.LayoutParams(-2, -2,
                Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        notification.bottomMargin = dp(26);
        root.addView(newPhotosButton, notification);
        newPhotosButton.setVisibility(View.GONE);

        return root;
    }

    private TextView label(String text, int size, int color) {
        TextView label = new TextView(this);
        label.setText(text);
        label.setTextColor(color);
        label.setTextSize(size);
        label.setGravity(Gravity.CENTER);
        return label;
    }

    private Button button(String text, Runnable action, boolean primary) {
        Button view = new Button(this);
        view.setText(text);
        view.setAllCaps(false);
        view.setTextColor(primary ? BACKGROUND : PAPER);
        view.setTextSize(15);
        view.setMinWidth(dp(68));
        view.setMinHeight(dp(46));
        view.setPadding(dp(14), 0, dp(14), 0);
        view.setBackground(panel(primary ? ACCENT : 0xff2c3a33, 12));
        LinearLayout.LayoutParams layout = new LinearLayout.LayoutParams(-2, dp(46));
        layout.setMargins(dp(4), dp(4), dp(4), dp(4));
        view.setLayoutParams(layout);
        view.setOnClickListener(v -> action.run());
        return view;
    }

    private ImageButton playbackButton(int icon, String label, Runnable action, boolean primary) {
        ImageButton view = new ImageButton(this);
        view.setImageResource(icon);
        view.setContentDescription(label);
        view.setColorFilter(primary ? BACKGROUND : PAPER);
        view.setScaleType(ImageButton.ScaleType.CENTER);
        view.setPadding(0, 0, 0, 0);
        view.setBackground(panel(primary ? ACCENT : 0xff2c3a33, 12));
        LinearLayout.LayoutParams layout = new LinearLayout.LayoutParams(dp(68), dp(46));
        layout.setMargins(dp(4), dp(4), dp(4), dp(4));
        view.setLayoutParams(layout);
        view.setFocusable(true);
        view.setOnClickListener(v -> {
            restartControlsTimeout();
            action.run();
        });
        return view;
    }

    private GradientDrawable panel(int color, int radius) {
        GradientDrawable drawable = new GradientDrawable();
        drawable.setColor(color);
        drawable.setCornerRadius(dp(radius));
        return drawable;
    }

    private int dp(int value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }

    private File folder() {
        File defaultFolder = new File(Environment.getExternalStorageDirectory(),
                "Pictures/AquaFrame");
        return new File(prefs.getString("folder", defaultFolder.getPath()));
    }

    private boolean hasStorage() {
        return checkSelfPermission(Manifest.permission.READ_EXTERNAL_STORAGE)
                == PackageManager.PERMISSION_GRANTED;
    }

    private void updateEmpty() {
        if (!hasStorage()) {
            emptyMessage.setText("Allow photo access to start your slideshow.");
        } else {
            emptyMessage.setText("No readable photos in this folder.\n" + folder().getPath());
        }
    }

    private void scan(boolean prompt) {
        if (!active) return;
        handler.removeCallbacks(rescan);
        if (!hasStorage()) {
            updateEmpty();
            if (prompt && !prefs.getBoolean("asked", false)) askStorage();
            return;
        }

        int ticket = ++scanId;
        File selected = folder();
        watchAlbum(selected);
        int order = prefs.getInt("album_order", AlbumOrder.FOLDER_ORDER);
        List<File> playing = order == photosOrder ? photos : Collections.emptyList();
        scanWorker.execute(() -> {
            List<File> result = PhotoLibrary.scan(selected);
            AlbumOrder.apply(result, order, playing);
            handler.post(() -> {
                if (!active || ticket != scanId) return;
                photosOrder = order;
                updateAlbum(result);
                if (selected.isDirectory() && selected.canRead()) {
                    RecentPhotos.Snapshot arrivals = recentPhotos.update(selected, result);
                    if (newPhotos.isEmpty() && arrivals.newArrival) bellPending = true;
                    newPhotos = arrivals.photos;
                } else {
                    newPhotos = Collections.emptyList();
                }
                updateRecentButton();
                handler.postDelayed(rescan, RESCAN_INTERVAL);
            });
        });
    }

    private void watchAlbum(File selected) {
        if (selected.equals(watchedFolder) || !selected.isDirectory()) return;
        stopAlbumObserver();
        watchedFolder = selected;
        albumObserver = new FileObserver(selected.getPath(),
                FileObserver.CLOSE_WRITE | FileObserver.MOVED_TO | FileObserver.MOVED_FROM | FileObserver.DELETE
                        | FileObserver.CREATE | FileObserver.DELETE_SELF | FileObserver.MOVE_SELF) {
            @Override public void onEvent(int event, String path) {
                if (path != null && path.startsWith(".")) return;
                handler.post(() -> {
                    if (!active || albumObserver != this) return;
                    if ((event & (FileObserver.DELETE_SELF | FileObserver.MOVE_SELF)) != 0) stopAlbumObserver();
                    handler.removeCallbacks(rescan);
                    handler.postDelayed(rescan, 1500);
                });
            }
        };
        albumObserver.startWatching();
    }

    private void stopAlbumObserver() {
        if (albumObserver != null) albumObserver.stopWatching();
        albumObserver = null;
        watchedFolder = null;
    }

    private void updateRecentButton() {
        boolean visible = !newPhotos.isEmpty() && recentPanel == null && controls.getVisibility() != View.VISIBLE;
        newPhotosButton.setVisibility(visible ? View.VISIBLE : View.GONE);
        photoInfo.setTranslationY(visible ? -dp(52) : 0);
        if (visible) {
            int count = newPhotos.size();
            newPhotosButton.setText(count + (count == 1 ? " new photo" : " new photos"));
            if (bellPending) {
                bellPending = false;
                if (!sleeping) playBell();
            }
        }
    }

    private void showRecentPhotos() {
        if (newPhotos.isEmpty() || recentPanel != null) return;
        recentPanel = new RecentPhotosPanel(this, newPhotos);
        recentPhotos.acknowledge(folder());
        newPhotos = Collections.emptyList();
        bellPending = false;
        handler.removeCallbacks(advance);
        motion.stop();
        recentPanel.setOnDismissListener(dialog -> {
            recentPanel = null;
            updateRecentButton();
            resumeMotion();
            scheduleSlide();
        });
        updateRecentButton();
        recentPanel.show();
    }

    private void playBell() {
        stopBell();
        AudioAttributes audio = new AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_NOTIFICATION)
                .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                .build();
        bell = MediaPlayer.create(this, R.raw.new_photo_bell, audio, 0);
        if (bell != null) {
            bell.setOnCompletionListener(player -> {
                if (player == bell) stopBell();
            });
            bell.start();
        }
    }

    private void stopBell() {
        if (bell != null) {
            bell.release();
            bell = null;
        }
    }

    private void updateAlbum(List<File> result) {
        if (photos.equals(result) && (displayed || loading)) {
            if (displayed && !loading && prefetching == null) preloadNeighbors();
            return;
        }
        File current = photos.isEmpty() ? null : photos.get(index);
        photos = result;
        cancelPhotoWork();
        if (photos.isEmpty()) {
            index = 0;
            displayed = false;
            clearPhoto();
            setControlsVisible(false);
            empty.setVisibility(View.VISIBLE);
            updateEmpty();
            scheduleSlide();
            return;
        }

        int retained = photos.indexOf(current);
        if (retained >= 0 && displayed) {
            index = retained;
            refreshControls();
            scheduleSlide();
            preloadNeighbors();
        } else {
            int saved = photos.indexOf(new File(prefs.getString("current", "")));
            index = saved >= 0 ? saved : 0;
            showPhoto(index, 1);
        }
    }

    private void cancelPhotoWork() {
        loadId++;
        loading = false;
        if (loadingPhoto != null) loadingPhoto.cancel(true);
        if (prefetching != null) prefetching.cancel(true);
        loadingPhoto = null;
        prefetching = null;
    }

    private void showPhoto(int first, int direction) {
        handler.removeCallbacks(advance);
        cancelPhotoWork();
        motion.stop();

        int ticket = loadId;
        pendingIndex = first;
        loading = true;
        List<File> album = photos;
        loadingPhoto = photoWorker.submit(() -> {
            Bitmap bitmap = null;
            int candidate = first;
            for (int tried = 0; tried < album.size(); tried++) {
                if (Thread.currentThread().isInterrupted()) return;
                bitmap = readPhoto(album.get(candidate));
                if (bitmap != null) break;
                candidate = nextIndex(candidate, direction, album.size());
            }
            final Bitmap loaded = bitmap;
            final int selected = candidate;
            LivePhoto live = loaded == null ? null : LivePhoto.find(album.get(selected), loaded);
            PhotoDetails details = loaded == null ? PhotoDetails.EMPTY : PhotoDetails.read(album.get(selected));
            handler.post(() -> {
                if (active && ticket == loadId && album == photos) {
                    finishPhoto(selected, loaded, live, details);
                }
            });
        });
    }

    private Bitmap readPhoto(File file) {
        try {
            return cache.load(file);
        } catch (RuntimeException ignored) {
            // Corrupt photos and cards removed during decoding can be skipped.
            return null;
        }
    }

    private void finishPhoto(int selected, Bitmap bitmap, LivePhoto live, PhotoDetails details) {
        loadingPhoto = null;
        loading = false;
        displayed = bitmap != null;
        displayedMotion = live;
        photoInfo.setDetails(details);
        if (displayed) {
            index = selected;
            displayPhoto(bitmap);
            resumeMotion();
            empty.setVisibility(View.GONE);
            prefs.edit().putString("current", photos.get(index).getPath())
                    .putInt("photo_width", bitmap.getWidth()).putInt("photo_height", bitmap.getHeight()).apply();
            preloadNeighbors();
        } else {
            clearPhoto();
            setControlsVisible(false);
            empty.setVisibility(View.VISIBLE);
            updateEmpty();
        }
        refreshControls();
        scheduleSlide();
    }

    private void preloadNeighbors() {
        if (photos.size() < 2) return;
        File next = photos.get(nextIndex(index, 1, photos.size()));
        File previous = photos.get(nextIndex(index, -1, photos.size()));
        prefetching = prefetchWorker.submit(() -> {
            readPhoto(next);
            if (!next.equals(previous) && !Thread.currentThread().isInterrupted()) {
                readPhoto(previous);
            }
        });
    }

    private void displayPhoto(Bitmap bitmap) {
        image.animate().cancel();
        clearSwipeOffset();
        boolean fade = prefs.getBoolean("fade", false) && image.getPhoto() != null;
        previousImage.setPhoto(fade ? image.getPhoto() : null);
        image.setAlpha(fade ? 0f : 1f);
        image.setPhoto(bitmap);
        if (fade) {
            image.animate().alpha(1).setDuration(280)
                    .withEndAction(() -> previousImage.setPhoto(null)).start();
        }
    }

    private void clearPhoto() {
        displayedMotion = null;
        motion.stop();
        image.animate().cancel();
        clearSwipeOffset();
        image.setAlpha(1f);
        image.setPhoto(null);
        previousImage.setPhoto(null);
        updateClock();
    }

    private static int nextIndex(int current, int offset, int count) {
        return (current + offset + count) % count;
    }

    private void move(int offset) {
        if (!photos.isEmpty()) {
            int from = loading ? pendingIndex : index;
            showPhoto(nextIndex(from, offset, photos.size()), offset);
        }
    }

    private void toggleControls() {
        if (displayed) {
            refreshControls();
            setControlsVisible(controls.getVisibility() != View.VISIBLE);
        }
    }

    private void setControlsVisible(boolean visible) {
        controls.setVisibility(visible ? View.VISIBLE : View.GONE);
        if (visible) {
            restartControlsTimeout();
        } else {
            handler.removeCallbacks(hideControls);
        }
        updateRecentButton();
        updateClock();
    }

    private void restartControlsTimeout() {
        handler.removeCallbacks(hideControls);
        handler.postDelayed(hideControls, CONTROLS_TIMEOUT);
    }

    private void refreshControls() {
        status.setText((index + 1) + " / " + photos.size());
        playButton.setImageResource(paused ? R.drawable.ic_play : R.drawable.ic_pause);
        playButton.setContentDescription(paused ? "Play" : "Pause");
        updateClock();
    }

    private void updateClock() {
        boolean showingPhoto = displayed && controls.getVisibility() != View.VISIBLE;
        boolean showInfo = prefs.getBoolean("show_info", true);
        clock.setVisibility(showingPhoto && !showInfo && prefs.getBoolean("show_clock", false)
                ? View.VISIBLE : View.GONE);
        photoInfo.setAutoShrink(prefs.getBoolean(AUTO_SHRINK_INFO, true));
        photoInfo.setVisibility(showingPhoto && showInfo && !sleeping ? View.VISIBLE : View.GONE);
    }

    private void updateWeather() {
        boolean daily = prefs.getBoolean("show_daily_forecast", false);
        boolean hourly = prefs.getBoolean("show_hourly_forecast", false);
        photoInfo.setForecastOptions(daily, hourly);
        // The display schedule also needs the weather location's coordinates.
        weather.configure(active && (prefs.getBoolean("show_info", true) || prefs.getBoolean("schedule", false)),
                prefs.getString("weather_location", ""), daily, hourly);
    }

    private void togglePlayback() {
        paused = !paused;
        if (paused) {
            motion.stop();
        } else {
            resumeMotion();
        }
        prefs.edit().putBoolean("paused", paused).apply();
        refreshControls();
        scheduleSlide();
    }

    private boolean canPlay() {
        return active && !loading && !paused && !sleeping && dashboard == null && recentPanel == null;
    }

    private void resumeMotion() {
        if (canPlay() && displayedMotion != null) {
            motion.show(displayedMotion);
        }
    }

    private void scheduleSlide() {
        handler.removeCallbacks(advance);
        if (canPlay() && displayed && photos.size() > 1) {
            handler.postDelayed(advance, 1000L * prefs.getInt("seconds", 15));
        }
    }

    private void askStorage() {
        prefs.edit().putBoolean("asked", true).apply();
        requestPermissions(new String[] {Manifest.permission.READ_EXTERNAL_STORAGE}, STORAGE_REQUEST);
    }

    @Override public void onRequestPermissionsResult(int request, String[] permissions, int[] grants) {
        super.onRequestPermissionsResult(request, permissions, grants);
        if (request == STORAGE_REQUEST) scan(false);
    }

    private void chooseFolder() {
        if (!hasStorage()) {
            askStorage();
            return;
        }
        List<String> choices = new ArrayList<>();
        File storage = Environment.getExternalStorageDirectory();
        choices.add(new File(storage, "Pictures/AquaFrame").getPath());
        choices.add(new File(storage, "Pictures").getPath());
        File[] volumes = new File("/storage").listFiles();
        if (volumes != null) {
            for (File volume : volumes) {
                if (volume.getName().matches("[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}")
                        && volume.isDirectory()) choices.add(volume.getPath());
            }
        }
        choices.add("Enter folder path…");
        new AlertDialog.Builder(this).setTitle("Photo folder")
                .setItems(choices.toArray(new String[0]), (d, which) -> {
                    if (which == choices.size() - 1) customFolder();
                    else setFolder(choices.get(which));
                }).setNegativeButton("Cancel", null).show();
    }

    private void customFolder() {
        EditText path = new EditText(this);
        path.setSingleLine();
        path.setText(folder().getPath());
        new AlertDialog.Builder(this).setTitle("Folder path").setView(path)
                .setPositiveButton("Use folder", (d, w) -> {
                    String value = path.getText().toString().trim();
                    if (new File(value).isAbsolute()) setFolder(value);
                    else new AlertDialog.Builder(this).setMessage("Enter a full folder path.")
                            .setPositiveButton("OK", null).show();
                }).setNegativeButton("Cancel", null).show();
    }

    private void setFolder(String path) {
        prefs.edit().putString("folder", path).remove("current").apply();
        openFolder();
    }

    private void openFolder() {
        if (recentPanel != null) recentPanel.dismiss();
        stopAlbumObserver();
        newPhotos = Collections.emptyList();
        bellPending = false;
        invalidateWork();
        photos = Collections.emptyList();
        displayed = false;
        index = 0;
        clearPhoto();
        setControlsVisible(false);
        empty.setVisibility(View.VISIBLE);
        emptyMessage.setText("Opening photo folder…");
        scan(false);
    }

    private void updateSettings(JSONObject settings) throws JSONException, IOException {
        String path = settings.getString("folder");
        int seconds = settings.getInt("seconds");
        int order = settingOption(settings.getString("order"), "folder", "newest", "shuffle");
        boolean fade = settingOption(settings.getString("transition"), "instant", "fade") == 1;
        boolean fill = settingOption(settings.getString("display"), "fit", "fill") == 1;
        boolean showClock = settings.getBoolean("showClock");
        boolean showInfo = settings.optBoolean("showInfo", prefs.getBoolean("show_info", true));
        String weatherLocation = settings.optString("weatherLocation", prefs.getString("weather_location", "")).trim();
        boolean daily = settings.optBoolean("showDailyForecast", prefs.getBoolean("show_daily_forecast", false));
        boolean hourly = settings.optBoolean("showHourlyForecast", prefs.getBoolean("show_hourly_forecast", false));
        int mode = settingOption(settings.getString("brightnessMode"), "system", "manual", "ambient");
        int percent = settings.getInt("brightnessPercent");
        boolean schedule = settings.optBoolean("scheduleEnabled", prefs.getBoolean("schedule", false));
        int scheduleOff = settings.has("scheduleOff") ? DisplaySchedule.parse(settings.getString("scheduleOff"))
                : prefs.getInt("schedule_off", DisplaySchedule.DEFAULT_OFF);
        int scheduleOn = settings.has("scheduleOn") ? DisplaySchedule.parse(settings.getString("scheduleOn"))
                : prefs.getInt("schedule_on", DisplaySchedule.DEFAULT_ON);
        int dim = settings.optInt("dimPercent", prefs.getInt("dim_percent", DisplaySchedule.DEFAULT_DIM_PERCENT));
        DashboardConfig previous = new DashboardConfig(prefs);
        DashboardConfig next = previous.updated(settings);
        // MQTT runs in the frame manager independently of the dashboard.
        boolean mqtt = settings.optBoolean("mqttEnabled", prefs.getBoolean("mqtt_enabled", false));
        String mqttHost = settings.optString("mqttHost", prefs.getString("mqtt_host", "")).trim();
        int mqttPort = settings.optInt("mqttPort", prefs.getInt("mqtt_port", 1883));
        String mqttUsername = settings.optString("mqttUsername", prefs.getString("mqtt_username", "")).trim();
        String mqttPassword = mqttUsername.isEmpty() ? ""
                : settings.optString("mqttPassword", prefs.getString("mqtt_password", ""));
        if (mqttPort < 1 || mqttPort > 65535 || (mqtt && mqttHost.isEmpty())
                || !mqttHost.matches("[A-Za-z0-9.:\\-]*")) {
            throw new IllegalArgumentException("Enter a valid MQTT broker address and port.");
        }
        if (scheduleOff == scheduleOn) {
            throw new IllegalArgumentException("Choose different times to turn the screen off and on.");
        }
        if (dim < DisplayBrightness.MIN_PERCENT || dim > 100) {
            throw new IllegalArgumentException("Invalid night brightness.");
        }
        boolean validDelay = false;
        for (int delay : DELAYS) validDelay |= seconds == delay;
        if (!validDelay || percent < DisplayBrightness.MIN_PERCENT || percent > 100) {
            throw new IllegalArgumentException("Invalid slideshow delay or brightness.");
        }
        if (weatherLocation.codePointCount(0, weatherLocation.length()) > 100
                || weatherLocation.chars().anyMatch(Character::isISOControl)) {
            throw new IllegalArgumentException("Enter a weather location of up to 100 characters.");
        }
        boolean changeFolder = !folder().getPath().equals(path);
        if (changeFolder && !isSharedFolder(new File(path))) {
            throw new IllegalArgumentException("Choose a readable folder on the frame’s shared storage.");
        }
        boolean changeOrder = prefs.getInt("album_order", AlbumOrder.FOLDER_ORDER) != order;
        SharedPreferences.Editor edit = prefs.edit().putString("folder", path)
                .putInt("seconds", seconds).putInt("album_order", order).putBoolean("fade", fade)
                .putBoolean("fill", fill).putBoolean("show_clock", showClock)
                .putBoolean("show_info", showInfo).putString("weather_location", weatherLocation)
                .putBoolean("show_daily_forecast", daily).putBoolean("show_hourly_forecast", hourly)
                .putInt("brightness_mode", mode).putInt("brightness_percent", percent)
                .putBoolean("schedule", schedule).putInt("schedule_off", scheduleOff)
                .putInt("schedule_on", scheduleOn).putInt("dim_percent", dim)
                .putBoolean("mqtt_enabled", mqtt).putString("mqtt_host", mqttHost).putInt("mqtt_port", mqttPort)
                .putString("mqtt_username", mqttUsername).putString("mqtt_password", mqttPassword);
        next.save(edit);
        if (changeFolder) edit.remove("current");
        if (!edit.commit()) throw new IOException("Could not save slideshow preferences");
        if (!previous.url.equals(next.url) || !previous.entities.equals(next.entities)
                || !previous.token.equals(next.token)) closeDashboard();
        applyScale();
        updateClock();
        updateWeather();
        if (!active) return;
        applyBrightness();
        if (changeFolder) {
            openFolder();
        } else {
            if (changeOrder) scan(false);
            scheduleSlide();
        }
    }

    private static int settingOption(String value, String... options) {
        for (int i = 0; i < options.length; i++) {
            if (options[i].equals(value)) return i;
        }
        throw new IllegalArgumentException("Invalid slideshow option.");
    }

    private static boolean isSharedFolder(File file) throws IOException {
        if (!file.isAbsolute() || !file.isDirectory() || !file.canRead()) return false;
        String path = file.getCanonicalPath();
        String shared = Environment.getExternalStorageDirectory().getCanonicalPath();
        return path.equals(shared) || path.startsWith(shared + File.separator)
                || path.matches("/storage/[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}(/.*)?");
    }

    private void settings() {
        restartControlsTimeout();
        String[] items = {"Wi-Fi", "Photo folder", "Time per photo", "Slideshow order", "Transition",
                "Fit or fill", "Info overlay", "Auto shrink info overlay", "Weather", "Separate clock",
                "Screen brightness", "Display schedule", "Home Assistant dashboard", "Refresh photos"};
        Runnable[] actions = {this::openWifi, this::chooseFolder, this::chooseDelay, this::chooseOrder,
                this::chooseTransition, this::chooseScale, this::chooseInfo, this::chooseAutoShrinkInfo,
                this::chooseWeather, this::chooseClock, this::chooseBrightness, this::chooseSchedule,
                this::configureDashboard, () -> scan(false)};
        new AlertDialog.Builder(this).setTitle("Slideshow settings")
                .setItems(items, (dialog, which) -> actions[which].run())
                .setNegativeButton("Done", null).show();
    }

    private EditText dashboardField(LinearLayout form, String title, String hint, String value, int type) {
        TextView heading = label(title, 15, PAPER);
        heading.setGravity(Gravity.START);
        form.addView(heading);
        EditText field = new EditText(this);
        field.setSingleLine();
        field.setInputType(InputType.TYPE_CLASS_TEXT | type);
        field.setHint(hint);
        field.setText(value);
        form.addView(field);
        return field;
    }

    private void configureDashboard() {
        DashboardConfig saved = new DashboardConfig(prefs);
        ScrollView scroll = new ScrollView(this);
        LinearLayout form = new LinearLayout(this);
        form.setOrientation(LinearLayout.VERTICAL);
        form.setPadding(dp(24), dp(12), dp(24), dp(8));
        scroll.addView(form);
        form.addView(label("For stock frames, set up tiles here or in the management app. "
                + "Anyone using the frame can access these controls.", 15, MUTED));
        EditText address = dashboardField(form, "Server URL", "https://home.example.com",
                saved.url, InputType.TYPE_TEXT_VARIATION_URI);
        EditText ids = dashboardField(form, "Entity IDs", "light.desk, sensor.temperature",
                saved.entities, InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        EditText token = dashboardField(form, "Long-lived access token",
                saved.token.isEmpty() ? "Paste token" : "Saved for this server", "", InputType.TYPE_TEXT_VARIATION_PASSWORD);
        form.addView(label("For a web dashboard, enter its full URL and leave both other fields blank. "
                + "Requires a compatible WebView.", 14, MUTED));
        AlertDialog.Builder builder = new AlertDialog.Builder(this).setTitle("Home Assistant dashboard")
                .setView(scroll).setPositiveButton("Save and open", null)
                .setNegativeButton("Cancel", null);
        if (!saved.url.isEmpty()) {
            builder.setNeutralButton("Clear", (d, w) -> prefs.edit().remove(DashboardConfig.URL_KEY)
                    .remove(DashboardConfig.ENTITIES_KEY).remove(DashboardConfig.TOKEN_KEY).apply());
        }
        AlertDialog dialog = builder.show();
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v -> {
            try {
                DashboardConfig config = new DashboardConfig(new DashboardConfig(prefs),
                        address.getText().toString(), ids.getText().toString(), token.getText().toString());
                if (config.url.isEmpty()) {
                    throw new DashboardConfig.Invalid(DashboardConfig.URL_FIELD, "Enter a Home Assistant address.");
                }
                SharedPreferences.Editor edit = prefs.edit();
                config.save(edit);
                edit.apply();
                dialog.dismiss();
                openDashboard();
            } catch (DashboardConfig.Invalid invalid) {
                EditText field = invalid.field == DashboardConfig.TOKEN_FIELD ? token
                        : invalid.field == DashboardConfig.ENTITIES_FIELD ? ids : address;
                for (EditText other : new EditText[] {address, ids, token}) other.setError(null);
                field.setError(invalid.getMessage());
                field.requestFocus();
            }
        });
    }

    private void openDashboard() {
        if (!active || sleeping || dashboard != null) return;
        DashboardConfig config = new DashboardConfig(prefs);
        if (DashboardUrl.parse(config.url) == null) {
            configureDashboard();
            return;
        }
        setControlsVisible(false);
        handler.removeCallbacks(advance);
        motion.stop();
        LinearLayout toolbar = new LinearLayout(this);
        toolbar.setGravity(Gravity.CENTER_VERTICAL);
        toolbar.addView(button("‹ Photos", this::closeDashboard, true));
        toolbar.addView(label("Home Assistant", 17, PAPER), new LinearLayout.LayoutParams(0, -2, 1));
        toolbar.addView(button("Reload", () -> {
            if (dashboard != null) dashboard.load();
        }, false));
        dashboard = new HomeAssistantPanel(this, config, toolbar);
        root.addView(dashboard, new FrameLayout.LayoutParams(-1, -1));
    }

    private void closeDashboard() {
        if (dashboard == null) return;
        root.removeView(dashboard);
        dashboard.close();
        dashboard = null;
        enterFullScreen();
        resumeMotion();
        scheduleSlide();
    }

    @Override public void onBackPressed() {
        if (dashboard != null) closeDashboard();
        else super.onBackPressed();
    }

    private void openWifi() {
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_VISIBLE);
        for (String action : new String[]{Settings.ACTION_WIFI_SETTINGS, Settings.ACTION_WIRELESS_SETTINGS}) {
            try {
                startActivity(new Intent(action));
                showWifiReturnButton();
                return;
            } catch (ActivityNotFoundException | SecurityException ignored) {
                // Some frame firmware exposes Wi-Fi inside its wireless settings.
            }
        }
        enterFullScreen();
        new AlertDialog.Builder(this).setTitle("Wi-Fi settings unavailable")
                .setMessage("This frame’s Android firmware does not expose a Wi-Fi settings screen.")
                .setPositiveButton("OK", null).show();
    }

    private void showWifiReturnButton() {
        if (overlayWindows == null || wifiReturnButton != null || !Settings.canDrawOverlays(this)) return;
        Button back = button("Back to frame", () -> {
            Intent resume = new Intent().setComponent(getComponentName());
            resume.addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP);
            startActivity(resume);
        }, true);
        int type = Build.VERSION.SDK_INT >= Build.VERSION_CODES.O
                ? WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY : WindowManager.LayoutParams.TYPE_PHONE;
        WindowManager.LayoutParams position = new WindowManager.LayoutParams(
                WindowManager.LayoutParams.WRAP_CONTENT, WindowManager.LayoutParams.WRAP_CONTENT,
                type, WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE, PixelFormat.TRANSLUCENT);
        position.gravity = Gravity.TOP | Gravity.RIGHT;
        position.x = dp(16);
        position.y = dp(64);
        position.setTitle("Aqua Wi-Fi return button");
        try {
            overlayWindows.addView(back, position);
            wifiReturnButton = back;
        } catch (WindowManager.BadTokenException | SecurityException ignored) {
            // The permission can change between the check and adding the window.
        }
    }

    private void removeWifiReturnButton() {
        if (wifiReturnButton != null) {
            overlayWindows.removeViewImmediate(wifiReturnButton);
            wifiReturnButton = null;
        }
    }

    private void chooseDelay() {
        int selected = 0;
        for (int i = 0; i < DELAYS.length; i++) {
            if (DELAYS[i] == prefs.getInt("seconds", 15)) selected = i;
        }
        new AlertDialog.Builder(this).setTitle("Time per photo")
                .setSingleChoiceItems(DELAY_LABELS, selected, (dialog, which) -> {
                    prefs.edit().putInt("seconds", DELAYS[which]).apply();
                    scheduleSlide();
                    dialog.dismiss();
                }).setNegativeButton("Cancel", null).show();
    }

    private void chooseOrder() {
        new AlertDialog.Builder(this).setTitle("Slideshow order")
                .setSingleChoiceItems(new String[] {"Folder order", "Newest files first", "Shuffle"},
                        prefs.getInt("album_order", AlbumOrder.FOLDER_ORDER), (dialog, which) -> {
                            prefs.edit().putInt("album_order", which).apply();
                            scan(false);
                            dialog.dismiss();
                        }).setNegativeButton("Cancel", null).show();
    }

    private void chooseTransition() {
        chooseToggle("Transition", "Instant", "Fade", "fade", false);
    }

    private void chooseClock() {
        chooseToggle("Separate clock when the info overlay is off", "Hide", "Show", "show_clock", false);
    }

    private void chooseInfo() {
        chooseToggle("Info overlay", "Hide", "Show", "show_info", true);
    }

    private void chooseAutoShrinkInfo() {
        chooseToggle("Auto shrink info overlay", "Off", "On", AUTO_SHRINK_INFO, true);
    }

    private void chooseWeather() {
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(dp(22), 0, dp(22), 0);
        EditText place = new EditText(this);
        place.setSingleLine();
        place.setHint("City or postal code");
        place.setFilters(new InputFilter[]{new InputFilter.LengthFilter(100)});
        place.setText(prefs.getString("weather_location", ""));
        content.addView(place);
        CheckBox daily = new CheckBox(this);
        daily.setText("Three-day forecast");
        daily.setChecked(prefs.getBoolean("show_daily_forecast", false));
        content.addView(daily);
        CheckBox hourly = new CheckBox(this);
        hourly.setText("24-hour weather chart");
        hourly.setChecked(prefs.getBoolean("show_hourly_forecast", false));
        content.addView(hourly);
        new AlertDialog.Builder(this).setTitle("Weather")
                .setMessage("Forecasts from Open-Meteo.")
                .setView(content).setPositiveButton("Save", (dialog, which) -> {
                    prefs.edit().putString("weather_location", place.getText().toString().trim())
                            .putBoolean("show_daily_forecast", daily.isChecked())
                            .putBoolean("show_hourly_forecast", hourly.isChecked()).apply();
                    updateWeather();
                }).setNegativeButton("Cancel", null).show();
    }

    private void chooseToggle(String title, String off, String on, String key, boolean defaultValue) {
        new AlertDialog.Builder(this).setTitle(title)
                .setSingleChoiceItems(new String[] {off, on},
                        prefs.getBoolean(key, defaultValue) ? 1 : 0, (dialog, which) -> {
                            prefs.edit().putBoolean(key, which == 1).apply();
                            updateClock();
                            updateWeather();
                            dialog.dismiss();
                        }).setNegativeButton("Cancel", null).show();
    }

    private void applyBrightness() {
        updateSchedule(true);
    }

    // Re-applies brightness only when the schedule phase changes, so the ambient sensor
    // is not restarted every minute.
    private void updateSchedule(boolean force) {
        handler.removeCallbacks(scheduleTick);
        if (!active) return;
        int phase = DisplaySchedule.FULL;
        if (prefs.getBoolean("schedule", false)) {
            long now = System.currentTimeMillis();
            double latitude = Double.NaN;
            double longitude = Double.NaN;
            if (prefs.getString("weather_location", "").equals(prefs.getString("sun_location", null))) {
                latitude = prefs.getFloat("sun_latitude", Float.NaN);
                longitude = prefs.getFloat("sun_longitude", Float.NaN);
            }
            int onMinute = prefs.getInt("schedule_on", DisplaySchedule.DEFAULT_ON);
            if (screenOffSince != 0 && DisplaySchedule.crossedWake(screenOffSince, now, onMinute)) {
                screenOffSince = 0;
                Log.i("AquaPhotos", "Scheduled wake cleared screen-off command");
            }
            phase = DisplaySchedule.phase(now, prefs.getInt("schedule_off", DisplaySchedule.DEFAULT_OFF),
                    onMinute, latitude, longitude);
            if (phase == DisplaySchedule.OFF && now < wakeUntil) phase = DisplaySchedule.DIM;
            handler.postDelayed(scheduleTick, 60000L - now % 60000L);
        }
        // Night mode is the schedule dimming or turning off the screen, whatever a manual
        // screen command does, so the management app can show it.
        boolean night = phase != DisplaySchedule.FULL;
        if (prefs.getBoolean("night_mode", false) != night) {
            prefs.edit().putBoolean("night_mode", night).apply();
        }
        if (screenOffSince != 0) phase = DisplaySchedule.OFF;
        if (!force && phase == displayPhase) return;
        displayPhase = phase;
        setSleeping(phase == DisplaySchedule.OFF);
        if (prefs.getBoolean("screen_asleep", false) != sleeping) {
            prefs.edit().putBoolean("screen_asleep", sleeping).apply();
        }
        int mode = prefs.getInt("brightness_mode", DisplayBrightness.AMBIENT);
        int percent = prefs.getInt("brightness_percent", 70);
        if (phase == DisplaySchedule.OFF) {
            brightness.off();
        } else if (phase == DisplaySchedule.DIM) {
            int dim = prefs.getInt("dim_percent", DisplaySchedule.DEFAULT_DIM_PERCENT);
            brightness.start(DisplayBrightness.MANUAL, mode == DisplayBrightness.MANUAL ? Math.min(dim, percent) : dim);
        } else {
            brightness.start(mode, percent);
        }
    }

    private void control(String screen, String playback) {
        if ("off".equals(screen) || "on".equals(screen)) {
            long now = System.currentTimeMillis();
            screenOffSince = "off".equals(screen) ? now : 0;
            Log.i("AquaPhotos", "Screen command: " + screen);
            // Turning the screen on during scheduled off hours wakes it as a tap would.
            wakeUntil = screenOffSince != 0 ? 0 : now + WAKE_DURATION;
            applyBrightness();
        } else if (screen != null) {
            throw new IllegalArgumentException("Unknown screen command.");
        }
        if ("next".equals(playback) || "previous".equals(playback)) {
            move("next".equals(playback) ? 1 : -1);
        } else if ("play".equals(playback) || "pause".equals(playback)) {
            if (paused != "pause".equals(playback)) togglePlayback();
        } else if (playback != null) {
            throw new IllegalArgumentException("Unknown playback command.");
        }
    }

    // A view in the slideshow cannot cover an open dialog or receive its VNC taps.
    // Put sleep in its own window and consume the entire wake gesture there.
    private void showSleepCover() {
        sleepCover = new Dialog(this, android.R.style.Theme_Material_NoActionBar_Fullscreen) {
            @Override public boolean dispatchTouchEvent(MotionEvent event) {
                if (event.getActionMasked() == MotionEvent.ACTION_DOWN && sleeping) {
                    control("on", null);
                }
                return true;
            }
        };
        sleepCover.setCancelable(false);
        View black = new View(this);
        black.setBackgroundColor(Color.BLACK);
        black.setContentDescription("Screen off. Tap to wake.");
        sleepCover.setContentView(black);
        sleepCover.getWindow().setWindowAnimations(0);
        sleepCover.getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        WindowManager.LayoutParams params = sleepCover.getWindow().getAttributes();
        params.screenBrightness = WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_OFF;
        sleepCover.getWindow().setAttributes(params);
        enterFullScreen(sleepCover.getWindow().getDecorView());
        sleepCover.show();
    }

    private void setSleeping(boolean sleep) {
        if (sleeping == sleep) return;
        sleeping = sleep;
        if (sleep) {
            closeDashboard();
            setControlsVisible(false);
            motion.stop();
            handler.removeCallbacks(advance);
            showSleepCover();
        } else {
            sleepCover.dismiss();
            sleepCover = null;
            updateClock();
            resumeMotion();
            scheduleSlide();
        }
    }

    private void rememberLocation(WeatherForecast forecast) {
        if (!Double.isFinite(forecast.latitude) || !Double.isFinite(forecast.longitude)) return;
        prefs.edit().putString("sun_location", prefs.getString("weather_location", ""))
                .putFloat("sun_latitude", (float) forecast.latitude)
                .putFloat("sun_longitude", (float) forecast.longitude).apply();
        updateSchedule(false);
    }

    private void chooseSchedule() {
        int[] times = {prefs.getInt("schedule_off", DisplaySchedule.DEFAULT_OFF),
                prefs.getInt("schedule_on", DisplaySchedule.DEFAULT_ON)};
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(dp(22), 0, dp(22), 0);
        CheckBox enabled = new CheckBox(this);
        enabled.setText("Use display schedule");
        enabled.setChecked(prefs.getBoolean("schedule", false));
        content.addView(enabled);
        String[] labels = {"Screen off at ", "Screen on at "};
        for (int i = 0; i < times.length; i++) {
            int which = i;
            Button time = new Button(this);
            time.setAllCaps(false);
            time.setText(labels[which] + DisplaySchedule.format(times[which]));
            time.setOnClickListener(v -> new TimePickerDialog(this, (picker, hour, minute) -> {
                times[which] = hour * 60 + minute;
                time.setText(labels[which] + DisplaySchedule.format(times[which]));
            }, times[which] / 60, times[which] % 60, DateFormat.is24HourFormat(this)).show());
            content.addView(time);
        }
        int start = prefs.getInt("dim_percent", DisplaySchedule.DEFAULT_DIM_PERCENT);
        TextView value = label("Brightness after sunset: " + start + "%", 15, PAPER);
        value.setPadding(0, dp(12), 0, 0);
        content.addView(value);
        SeekBar slider = new SeekBar(this);
        slider.setMax(100 - DisplayBrightness.MIN_PERCENT);
        slider.setProgress(start - DisplayBrightness.MIN_PERCENT);
        slider.setOnSeekBarChangeListener(new SeekBar.OnSeekBarChangeListener() {
            @Override public void onProgressChanged(SeekBar bar, int progress, boolean fromUser) {
                value.setText("Brightness after sunset: " + (progress + DisplayBrightness.MIN_PERCENT) + "%");
            }
            @Override public void onStartTrackingTouch(SeekBar bar) {}
            @Override public void onStopTrackingTouch(SeekBar bar) {}
        });
        content.addView(slider);
        new AlertDialog.Builder(this).setTitle("Display schedule")
                .setMessage("Dims after sunset at the weather location, turns off overnight, "
                        + "and returns to full brightness after sunrise. Tap the dark screen to wake it.")
                .setView(content).setPositiveButton("Save", (dialog, which) -> {
                    if (times[0] == times[1]) {
                        new AlertDialog.Builder(this)
                                .setMessage("Choose different times to turn the screen off and on.")
                                .setPositiveButton("OK", null).show();
                        return;
                    }
                    prefs.edit().putBoolean("schedule", enabled.isChecked())
                            .putInt("schedule_off", times[0]).putInt("schedule_on", times[1])
                            .putInt("dim_percent", slider.getProgress() + DisplayBrightness.MIN_PERCENT).apply();
                    updateWeather();
                    applyBrightness();
                }).setNegativeButton("Cancel", null).show();
    }

    private void chooseBrightness() {
        String[] modes = {"System default", "Manual", brightness.hasLightSensor()
                ? "Ambient light" : "Ambient light (uses system brightness)"};
        int selected = prefs.getInt("brightness_mode", DisplayBrightness.AMBIENT);
        new AlertDialog.Builder(this).setTitle("Screen brightness")
                .setSingleChoiceItems(modes, selected < modes.length ? selected : 0,
                        (dialog, which) -> {
                            dialog.dismiss();
                            if (which == DisplayBrightness.MANUAL) {
                                chooseManualBrightness();
                            } else {
                                prefs.edit().putInt("brightness_mode", which).apply();
                                applyBrightness();
                            }
                        }).setNegativeButton("Cancel", null).show();
    }

    private void chooseManualBrightness() {
        int start = Math.max(DisplayBrightness.MIN_PERCENT,
                prefs.getInt("brightness_percent", 70));
        LinearLayout preview = new LinearLayout(this);
        preview.setOrientation(LinearLayout.VERTICAL);
        preview.setPadding(dp(24), dp(12), dp(24), dp(12));
        TextView value = label(start + "%", 16, PAPER);
        preview.addView(value);
        SeekBar slider = new SeekBar(this);
        slider.setMax(100 - DisplayBrightness.MIN_PERCENT);
        slider.setProgress(start - DisplayBrightness.MIN_PERCENT);
        preview.addView(slider);
        AlertDialog dialog = new AlertDialog.Builder(this).setTitle("Manual brightness")
                .setView(preview).setNegativeButton("Cancel", null)
                .setPositiveButton("Apply", (d, w) -> {
                    prefs.edit().putInt("brightness_mode", DisplayBrightness.MANUAL)
                            .putInt("brightness_percent", slider.getProgress()
                                    + DisplayBrightness.MIN_PERCENT).apply();
                    applyBrightness();
                }).create();
        dialog.setOnShowListener(d -> DisplayBrightness.setLevel(dialog.getWindow(),
                DisplayBrightness.manualLevel(start)));
        slider.setOnSeekBarChangeListener(new SeekBar.OnSeekBarChangeListener() {
            @Override public void onProgressChanged(SeekBar bar, int progress, boolean fromUser) {
                int percent = progress + DisplayBrightness.MIN_PERCENT;
                value.setText(percent + "%");
                if (dialog.isShowing()) DisplayBrightness.setLevel(dialog.getWindow(),
                        DisplayBrightness.manualLevel(percent));
            }
            @Override public void onStartTrackingTouch(SeekBar bar) {}
            @Override public void onStopTrackingTouch(SeekBar bar) {}
        });
        dialog.show();
    }

    private void chooseScale() {
        new AlertDialog.Builder(this).setTitle("Photo display")
                .setSingleChoiceItems(new String[] {"Fit entire photo", "Fill screen"},
                        prefs.getBoolean("fill", false) ? 1 : 0, (dialog, which) -> {
                            prefs.edit().putBoolean("fill", which == 1).apply();
                            applyScale();
                            dialog.dismiss();
                        }).setNegativeButton("Cancel", null).show();
    }

    private void applyScale() {
        boolean fill = prefs.getBoolean("fill", false);
        image.setFill(fill);
        previousImage.setFill(fill);
        motion.setFill(fill);
    }
}
