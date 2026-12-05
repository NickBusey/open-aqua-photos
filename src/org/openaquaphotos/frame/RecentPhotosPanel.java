package org.openaquaphotos.frame;

import android.app.Activity;
import android.app.Dialog;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.util.LruCache;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.BaseAdapter;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.GridView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;
import java.io.File;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;

final class RecentPhotosPanel extends Dialog {
    private final Activity activity;
    private final List<File> photos;
    private final LinearLayout toolbar;
    private final TextView title;
    private final GridView grid;
    private final FrameLayout viewer;
    private final FramePhotoView image;
    private final TextView message;
    private final Button previous;
    private final Button next;
    private final Button back;
    private final ExecutorService decoder = Executors.newFixedThreadPool(2);
    private final LruCache<File, Bitmap> thumbnails = new LruCache<>(42);
    private Future<?> loadingPhoto;
    private int current = -1;

    RecentPhotosPanel(Activity owner, List<File> photos) {
        super(owner, android.R.style.Theme_Material_NoActionBar_Fullscreen);
        activity = owner;
        this.photos = photos;
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                | View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
        LinearLayout content = new LinearLayout(activity);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setBackgroundColor(0xff101613);
        content.setPadding(dp(18), dp(12), dp(18), dp(12));

        LinearLayout header = new LinearLayout(activity);
        header.setGravity(Gravity.CENTER_VERTICAL);
        title = label("New photos", 23);
        header.addView(title, new LinearLayout.LayoutParams(0, -2, 1f));
        back = button("Back to thumbnails", this::showGrid);
        header.addView(back);
        header.addView(button("Done", this::dismiss));
        content.addView(header);

        grid = new GridView(activity);
        grid.setNumColumns(GridView.AUTO_FIT);
        grid.setColumnWidth(dp(144));
        grid.setStretchMode(GridView.STRETCH_COLUMN_WIDTH);
        grid.setHorizontalSpacing(dp(8));
        grid.setVerticalSpacing(dp(8));
        grid.setAdapter(new PhotoAdapter());
        grid.setOnItemClickListener((parent, view, position, id) -> showPhoto(position));
        content.addView(grid, new LinearLayout.LayoutParams(-1, 0, 1f));

        viewer = new FrameLayout(activity);
        viewer.setBackgroundColor(Color.BLACK);
        image = new FramePhotoView(activity);
        image.setContentDescription("Enlarged photo");
        viewer.addView(image, new FrameLayout.LayoutParams(-1, -1));
        message = label("", 16);
        viewer.addView(message, new FrameLayout.LayoutParams(-2, -2, Gravity.CENTER));
        content.addView(viewer, new LinearLayout.LayoutParams(-1, 0, 1f));

        toolbar = new LinearLayout(activity);
        toolbar.setGravity(Gravity.CENTER);
        previous = button("Previous", () -> showPhoto(current - 1));
        next = button("Next", () -> showPhoto(current + 1));
        toolbar.addView(previous);
        toolbar.addView(next);
        content.addView(toolbar);
        setContentView(content);
        showGrid();
    }

    @Override public void onBackPressed() {
        if (current >= 0) {
            showGrid();
        } else {
            super.onBackPressed();
        }
    }

    @Override protected void onStop() {
        decoder.shutdownNow();
        super.onStop();
    }

    private void showGrid() {
        if (loadingPhoto != null) loadingPhoto.cancel(true);
        current = -1;
        image.setPhoto(null);
        title.setText("New photos (" + photos.size() + ")");
        grid.setVisibility(View.VISIBLE);
        viewer.setVisibility(View.GONE);
        toolbar.setVisibility(View.GONE);
        back.setVisibility(View.GONE);
    }

    private void showPhoto(int position) {
        if (position < 0 || position >= photos.size()) return;
        if (loadingPhoto != null) loadingPhoto.cancel(true);
        current = position;
        File photo = photos.get(position);
        title.setText((position + 1) + " / " + photos.size());
        back.setVisibility(View.VISIBLE);
        grid.setVisibility(View.GONE);
        viewer.setVisibility(View.VISIBLE);
        toolbar.setVisibility(View.VISIBLE);
        previous.setEnabled(position > 0);
        next.setEnabled(position + 1 < photos.size());
        Bitmap preview = thumbnails.get(photo);
        image.setPhoto(preview);
        message.setText("Loading photo…");
        message.setVisibility(preview == null ? View.VISIBLE : View.GONE);
        loadingPhoto = decoder.submit(() -> {
            Bitmap full = read(photo, PhotoLibrary.MAX_DIMENSION);
            activity.runOnUiThread(() -> {
                if (!isShowing() || current != position) return;
                if (full != null) {
                    image.setPhoto(full);
                    message.setVisibility(View.GONE);
                } else if (preview == null) {
                    message.setText("Photo unavailable");
                }
            });
        });
    }

    private Button button(String caption, Runnable action) {
        Button button = new Button(activity);
        button.setAllCaps(false);
        button.setText(caption);
        button.setOnClickListener(view -> action.run());
        return button;
    }

    private TextView label(String caption, int size) {
        TextView label = new TextView(activity);
        label.setText(caption);
        label.setTextColor(0xfff1f2e9);
        label.setTextSize(size);
        return label;
    }

    private int dp(int amount) {
        return Math.round(amount * activity.getResources().getDisplayMetrics().density);
    }

    private static Bitmap read(File photo, int size) {
        try {
            return PhotoLibrary.read(photo, size);
        } catch (RuntimeException ignored) {
            return null;
        }
    }

    private final class Thumbnail extends ImageView {
        Future<?> loading;

        Thumbnail() {
            super(activity);
            setLayoutParams(new GridView.LayoutParams(-1, dp(144)));
            setScaleType(ScaleType.CENTER_CROP);
            setBackgroundColor(0xff2c3a33);
        }
    }

    private final class PhotoAdapter extends BaseAdapter {
        @Override public int getCount() { return photos.size(); }
        @Override public File getItem(int position) { return photos.get(position); }
        @Override public long getItemId(int position) { return position; }

        @Override public View getView(int position, View recycled, ViewGroup parent) {
            Thumbnail cell = recycled == null ? new Thumbnail() : (Thumbnail) recycled;
            if (cell.loading != null) cell.loading.cancel(true);
            File photo = getItem(position);
            cell.setTag(photo);
            cell.setContentDescription("Open " + photo.getName());
            Bitmap cached = thumbnails.get(photo);
            cell.setImageBitmap(cached);
            if (cached == null && !decoder.isShutdown()) {
                cell.loading = decoder.submit(() -> {
                    Bitmap thumb = read(photo, 320);
                    if (thumb != null) thumbnails.put(photo, thumb);
                    activity.runOnUiThread(() -> {
                        if (isShowing() && photo.equals(cell.getTag())) cell.setImageBitmap(thumb);
                    });
                });
            }
            return cell;
        }
    }
}
