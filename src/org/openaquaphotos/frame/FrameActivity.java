package org.openaquaphotos.frame;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Bundle;
import android.os.Environment;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.SeekBar;
import android.widget.TextClock;
import android.widget.TextView;
import java.io.File;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Random;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;

public final class FrameActivity extends Activity {
    private static final int STORAGE_REQUEST = 1;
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
    private SharedPreferences prefs;
    private FramePhotoView image;
    private FramePhotoView previousImage;
    private LinearLayout clock;
    private DisplayBrightness brightness;
    private long shuffleSeed;
    private LinearLayout empty;
    private LinearLayout controls;
    private TextView status;
    private TextView emptyMessage;
    private Button playButton;
    private List<File> photos = Collections.emptyList();
    private int index;
    private int scanId;
    private int loadId;
    private boolean paused;
    private boolean active;
    private boolean displayed;
    private boolean loading;
    private float touchStart;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        prefs = getSharedPreferences("frame", MODE_PRIVATE);
        paused = prefs.getBoolean("paused", false);
        if (!prefs.contains("shuffle_seed")) {
            prefs.edit().putLong("shuffle_seed", new Random().nextLong()).apply();
        }
        shuffleSeed = prefs.getLong("shuffle_seed", 0);
        brightness = new DisplayBrightness(this, getWindow());
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        setContentView(buildScreen());
        enterFullScreen();
    }

    @Override public void onResume() {
        super.onResume();
        active = true;
        applyBrightness();
        scheduleSlide();
        scan(true);
    }

    @Override public void onPause() {
        active = false;
        brightness.stop();
        invalidateWork();
        super.onPause();
    }

    @Override public void onDestroy() {
        invalidateWork();
        scanWorker.shutdownNow();
        photoWorker.shutdownNow();
        prefetchWorker.shutdownNow();
        super.onDestroy();
    }

    private void invalidateWork() {
        scanId++;
        cancelPhotoWork();
        handler.removeCallbacks(advance);
        handler.removeCallbacks(rescan);
    }

    @Override public void onWindowFocusChanged(boolean focus) {
        super.onWindowFocusChanged(focus);
        if (focus) enterFullScreen();
    }

    private void enterFullScreen() {
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                | View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                | View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
    }

    private View buildScreen() {
        FrameLayout root = new FrameLayout(this);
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
        applyScale();
        image.setContentDescription("Current photo");
        image.setOnClickListener(v -> toggleControls());
        image.setOnTouchListener((v, event) -> {
            if (event.getActionMasked() == MotionEvent.ACTION_DOWN) touchStart = event.getX();
            if (event.getActionMasked() == MotionEvent.ACTION_UP) {
                float delta = event.getX() - touchStart;
                if (Math.abs(delta) > dp(44)) {
                    move(delta < 0 ? 1 : -1);
                } else {
                    v.performClick();
                }
            }
            return true;
        });
        root.addView(image, new FrameLayout.LayoutParams(-1, -1));

        empty = new LinearLayout(this);
        empty.setOrientation(LinearLayout.VERTICAL);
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
        row.addView(button("Previous", () -> move(-1), false));
        playButton = button("Pause", this::togglePlayback, true);
        row.addView(playButton);
        row.addView(button("Next", () -> move(1), false));
        row.addView(button("Settings", this::settings, false));
        controls.addView(row);
        FrameLayout.LayoutParams dock = new FrameLayout.LayoutParams(-2, -2,
                Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        dock.setMargins(dp(12), 0, dp(12), dp(26));
        root.addView(controls, dock);
        controls.setVisibility(View.GONE);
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
        int order = prefs.getInt("album_order", AlbumOrder.FOLDER_ORDER);
        scanWorker.execute(() -> {
            List<File> result = PhotoLibrary.scan(selected);
            AlbumOrder.apply(result, order, shuffleSeed);
            handler.post(() -> {
                if (!active || ticket != scanId) return;
                updateAlbum(result);
                handler.postDelayed(rescan, 45000);
            });
        });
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
            controls.setVisibility(View.GONE);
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
        Bitmap ready = cache.find(photos.get(first));
        if (ready != null) {
            finishPhoto(first, ready);
            return;
        }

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
            handler.post(() -> {
                if (active && ticket == loadId && album == photos) {
                    finishPhoto(selected, loaded);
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

    private void finishPhoto(int selected, Bitmap bitmap) {
        loadingPhoto = null;
        loading = false;
        displayed = bitmap != null;
        if (displayed) {
            index = selected;
            displayPhoto(bitmap);
            empty.setVisibility(View.GONE);
            prefs.edit().putString("current", photos.get(index).getPath())
                    .putInt("photo_width", bitmap.getWidth()).putInt("photo_height", bitmap.getHeight()).apply();
            preloadNeighbors();
        } else {
            clearPhoto();
            controls.setVisibility(View.GONE);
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
        image.animate().cancel();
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
            controls.setVisibility(controls.getVisibility() == View.VISIBLE ? View.GONE : View.VISIBLE);
            updateClock();
        }
    }

    private void refreshControls() {
        status.setText((index + 1) + " / " + photos.size());
        playButton.setText(paused ? "Play" : "Pause");
        updateClock();
    }

    private void updateClock() {
        clock.setVisibility(displayed && prefs.getBoolean("show_clock", false)
                && controls.getVisibility() != View.VISIBLE ? View.VISIBLE : View.GONE);
    }

    private void togglePlayback() {
        paused = !paused;
        prefs.edit().putBoolean("paused", paused).apply();
        refreshControls();
        scheduleSlide();
    }

    private void scheduleSlide() {
        handler.removeCallbacks(advance);
        if (active && displayed && !loading && !paused && photos.size() > 1) {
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
        invalidateWork();
        prefs.edit().putString("folder", path).remove("current").apply();
        photos = Collections.emptyList();
        displayed = false;
        index = 0;
        clearPhoto();
        controls.setVisibility(View.GONE);
        empty.setVisibility(View.VISIBLE);
        emptyMessage.setText("Opening photo folder…");
        scan(false);
    }

    private void settings() {
        String[] items = {"Photo folder", "Time per photo", "Slideshow order", "Transition",
                "Fit or fill", "Show date and time", "Screen brightness", "Refresh photos"};
        Runnable[] actions = {this::chooseFolder, this::chooseDelay, this::chooseOrder,
                this::chooseTransition, this::chooseScale, this::chooseClock,
                this::chooseBrightness, () -> scan(false)};
        new AlertDialog.Builder(this).setTitle("Slideshow settings")
                .setItems(items, (dialog, which) -> actions[which].run())
                .setNegativeButton("Done", null).show();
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
        chooseToggle("Transition", "Instant", "Fade", "fade");
    }

    private void chooseClock() {
        chooseToggle("Show date and time", "Hide", "Show", "show_clock");
    }

    private void chooseToggle(String title, String off, String on, String key) {
        new AlertDialog.Builder(this).setTitle(title)
                .setSingleChoiceItems(new String[] {off, on},
                        prefs.getBoolean(key, false) ? 1 : 0, (dialog, which) -> {
                            prefs.edit().putBoolean(key, which == 1).apply();
                            updateClock();
                            dialog.dismiss();
                        }).setNegativeButton("Cancel", null).show();
    }

    private void applyBrightness() {
        brightness.start(prefs.getInt("brightness_mode", DisplayBrightness.SYSTEM),
                prefs.getInt("brightness_percent", 70));
    }

    private void chooseBrightness() {
        String[] modes = brightness.hasLightSensor()
                ? new String[] {"System default", "Manual", "Ambient light"}
                : new String[] {"System default", "Manual"};
        int selected = prefs.getInt("brightness_mode", DisplayBrightness.SYSTEM);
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
    }
}
