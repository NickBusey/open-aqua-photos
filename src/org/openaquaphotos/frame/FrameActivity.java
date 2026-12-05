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
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;
import java.io.File;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class FrameActivity extends Activity {
    private static final int STORAGE_REQUEST = 1;
    private static final int[] DELAYS = {5, 10, 15, 30, 60};
    private static final int PAPER = 0xfff1f2e9;
    private static final int MUTED = 0xffb6c3b7;
    private static final int ACCENT = 0xffd7e5cc;
    private static final int BACKGROUND = 0xff101613;

    private final Handler handler = new Handler(Looper.getMainLooper());
    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private final Runnable advance = () -> move(1);
    private final Runnable rescan = () -> scan(false);
    private SharedPreferences prefs;
    private ImageView image;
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
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        setContentView(buildScreen());
        enterFullScreen();
    }

    @Override public void onResume() {
        super.onResume();
        active = true;
        scheduleSlide();
        scan(true);
    }

    @Override public void onPause() {
        active = false;
        invalidateWork();
        super.onPause();
    }

    @Override public void onDestroy() {
        invalidateWork();
        worker.shutdownNow();
        super.onDestroy();
    }

    private void invalidateWork() {
        scanId++;
        loadId++;
        loading = false;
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
        image = new ImageView(this);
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
        worker.execute(() -> {
            List<File> result = PhotoLibrary.scan(selected);
            handler.post(() -> {
                if (!active || ticket != scanId) return;
                updateAlbum(result);
                handler.postDelayed(rescan, 45000);
            });
        });
    }

    private void updateAlbum(List<File> result) {
        if (photos.equals(result) && (displayed || loading)) return;
        File current = photos.isEmpty() ? null : photos.get(index);
        photos = result;
        loadId++;
        loading = false;
        if (photos.isEmpty()) {
            index = 0;
            displayed = false;
            image.setImageDrawable(null);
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
        } else {
            int saved = photos.indexOf(new File(prefs.getString("current", "")));
            index = saved >= 0 ? saved : 0;
            showPhoto(index, 1);
        }
    }

    private void showPhoto(int first, int direction) {
        handler.removeCallbacks(advance);
        int ticket = ++loadId;
        loading = true;
        List<File> album = photos;
        worker.execute(() -> {
            Bitmap bitmap = null;
            int candidate = first;
            for (int tried = 0; tried < album.size(); tried++) {
                try {
                    bitmap = PhotoLibrary.read(album.get(candidate));
                } catch (RuntimeException ignored) {
                    // Corrupt photos and cards removed mid-read can be skipped.
                }
                if (bitmap != null) break;
                candidate = nextIndex(candidate, direction, album.size());
            }
            final Bitmap loaded = bitmap;
            final int selected = candidate;
            handler.post(() -> {
                if (!active || ticket != loadId || album != photos) {
                    if (loaded != null) loaded.recycle();
                    return;
                }
                loading = false;
                displayed = loaded != null;
                if (displayed) {
                    index = selected;
                    image.setImageBitmap(loaded);
                    empty.setVisibility(View.GONE);
                    prefs.edit().putString("current", album.get(index).getPath()).apply();
                } else {
                    image.setImageDrawable(null);
                    controls.setVisibility(View.GONE);
                    empty.setVisibility(View.VISIBLE);
                    updateEmpty();
                }
                refreshControls();
                scheduleSlide();
            });
        });
    }

    private static int nextIndex(int current, int offset, int count) {
        return (current + offset + count) % count;
    }

    private void move(int offset) {
        if (!loading && !photos.isEmpty()) {
            showPhoto(nextIndex(index, offset, photos.size()), offset);
        }
    }

    private void toggleControls() {
        if (displayed) {
            refreshControls();
            controls.setVisibility(controls.getVisibility() == View.VISIBLE ? View.GONE : View.VISIBLE);
        }
    }

    private void refreshControls() {
        status.setText((index + 1) + " / " + photos.size());
        playButton.setText(paused ? "Play" : "Pause");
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
        image.setImageDrawable(null);
        controls.setVisibility(View.GONE);
        empty.setVisibility(View.VISIBLE);
        emptyMessage.setText("Opening photo folder…");
        scan(false);
    }

    private void settings() {
        new AlertDialog.Builder(this).setTitle("Slideshow settings")
                .setItems(new String[] {"Photo folder", "Time per photo", "Fit or fill", "Refresh photos"},
                        (dialog, which) -> {
                            if (which == 0) chooseFolder();
                            else if (which == 1) chooseDelay();
                            else if (which == 2) chooseScale();
                            else scan(false);
                        }).setNegativeButton("Done", null).show();
    }

    private void chooseDelay() {
        String[] labels = new String[DELAYS.length];
        int selected = 0;
        for (int i = 0; i < DELAYS.length; i++) {
            labels[i] = DELAYS[i] + " seconds";
            if (DELAYS[i] == prefs.getInt("seconds", 15)) selected = i;
        }
        new AlertDialog.Builder(this).setTitle("Time per photo")
                .setSingleChoiceItems(labels, selected, (dialog, which) -> {
                    prefs.edit().putInt("seconds", DELAYS[which]).apply();
                    scheduleSlide();
                    dialog.dismiss();
                }).setNegativeButton("Cancel", null).show();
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
        image.setScaleType(prefs.getBoolean("fill", false)
                ? ImageView.ScaleType.CENTER_CROP : ImageView.ScaleType.FIT_CENTER);
    }
}
