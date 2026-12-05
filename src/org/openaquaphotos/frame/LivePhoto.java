package org.openaquaphotos.frame;

import android.graphics.Bitmap;
import android.media.MediaPlayer;
import android.util.Xml;
import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.io.RandomAccessFile;
import java.io.StringReader;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import org.xmlpull.v1.XmlPullParser;
import org.xmlpull.v1.XmlPullParserException;

final class LivePhoto {
    private static final String XMP = "http://ns.adobe.com/xap/1.0/\0";
    private static final String CAMERA = "http://ns.google.com/photos/1.0/camera/";
    private static final String ITEM = "http://ns.google.com/photos/1.0/container/item/";
    private static final String CONTAINER = "http://ns.google.com/photos/1.0/container/";
    private static final int FTYP = 0x66747970;

    private final File file;
    private final long offset;
    private final long length;
    private final int posterWidth;
    private final int posterHeight;
    private final int posterRotation;

    private LivePhoto(File file, long offset, long length) {
        this(file, offset, length, 0, 0, 0);
    }

    private LivePhoto(File file, long offset, long length,
                      int posterWidth, int posterHeight, int posterRotation) {
        this.file = file;
        this.offset = offset;
        this.length = length;
        this.posterWidth = posterWidth;
        this.posterHeight = posterHeight;
        this.posterRotation = posterRotation;
    }

    void setSource(MediaPlayer player) throws IOException {
        try (FileInputStream stream = new FileInputStream(file)) {
            player.setDataSource(stream.getFD(), offset, length);
        }
    }

    static LivePhoto find(File photo, Bitmap poster) {
        LivePhoto video = findVideo(photo);
        if (video == null) return null;
        return new LivePhoto(video.file, video.offset, video.length, poster.getWidth(),
                poster.getHeight(), PhotoLibrary.quarterTurn(photo));
    }

    int correctionFor(int width, int height) {
        // MediaPlayer reports the dimensions after applying the movie track rotation.
        // A sideways clip can inherit the still image's EXIF rotation.
        return FramePhotoView.oppositeOrientation(posterWidth, posterHeight, width, height)
                ? posterRotation : 0;
    }

    private static LivePhoto findVideo(File photo) {
        try {
            LivePhoto embedded = embeddedVideo(photo);
            if (embedded != null) return embedded;
        } catch (IOException | XmlPullParserException | IllegalArgumentException | SecurityException ignored) {
            // Missing or damaged motion metadata still leaves a usable photo.
        }
        try {
            return companion(photo);
        } catch (IOException | SecurityException ignored) {
            return null;
        }
    }

    private static LivePhoto companion(File photo) throws IOException {
        File directory = photo.getParentFile();
        if (directory == null) return null;
        String name = photo.getName();
        String stem = name.substring(0, name.lastIndexOf('.'));
        for (String extension : new String[]{".mov", ".mp4"}) {
            File managed = new File(directory, name + extension);
            if (isCompanion(managed, directory)) return new LivePhoto(managed, 0, managed.length());
        }
        String mp4 = stem + ".mp4";
        String mov = stem + ".mov";
        File[] candidates = directory.listFiles((base, entry) ->
                mp4.equalsIgnoreCase(entry) || mov.equalsIgnoreCase(entry));
        if (candidates == null) return null;
        File fallback = null;
        for (File candidate : candidates) {
            if (!isCompanion(candidate, directory)) continue;
            if (candidate.getName().toLowerCase(Locale.ROOT).endsWith(".mp4")) {
                return new LivePhoto(candidate, 0, candidate.length());
            }
            fallback = candidate;
        }
        return fallback == null ? null : new LivePhoto(fallback, 0, fallback.length());
    }

    private static boolean isCompanion(File candidate, File directory) throws IOException {
        return candidate.isFile() && candidate.length() >= 16
                && directory.getCanonicalFile().equals(candidate.getCanonicalFile().getParentFile());
    }

    private static LivePhoto embeddedVideo(File photo) throws IOException, XmlPullParserException {
        try (RandomAccessFile input = new RandomAccessFile(photo, "r")) {
            if (input.readUnsignedShort() != 0xffd8) return null;
            long fileLength = input.length();
            while (input.getFilePointer() + 4 < fileLength && input.readUnsignedByte() == 0xff) {
                int marker;
                do {
                    marker = input.readUnsignedByte();
                } while (marker == 0xff);
                if (marker == 0xda || marker == 0xd9) break;
                int size = input.readUnsignedShort() - 2;
                long end = input.getFilePointer() + size;
                if (size < 0 || end > fileLength) break;
                if (marker == 0xe1 && size > XMP.length()) {
                    byte[] header = new byte[XMP.length()];
                    input.readFully(header);
                    if (XMP.equals(new String(header, StandardCharsets.US_ASCII))) {
                        byte[] xml = new byte[size - header.length];
                        input.readFully(xml);
                        LivePhoto video = parseMotionPhoto(photo, new String(xml, StandardCharsets.UTF_8), end, fileLength);
                        if (video != null) {
                            input.seek(video.offset + 4);
                            if (input.readInt() == FTYP) return video;
                        }
                    }
                }
                input.seek(end);
            }
            return null;
        }
    }

    private static LivePhoto parseMotionPhoto(File photo, String metadata, long xmpEnd, long fileLength)
            throws XmlPullParserException, IOException {
        XmlPullParser xml = Xml.newPullParser();
        xml.setFeature(XmlPullParser.FEATURE_PROCESS_NAMESPACES, true);
        xml.setInput(new StringReader(metadata));
        String motion = null;
        long microVideoLength = 0;
        int directoryDepth = -1;
        List<MotionItem> items = new ArrayList<>();
        for (int event = xml.getEventType(); event != XmlPullParser.END_DOCUMENT; event = xml.next()) {
            if (event == XmlPullParser.END_TAG && xml.getDepth() == directoryDepth) directoryDepth = -1;
            if (event != XmlPullParser.START_TAG) continue;
            String flag = xml.getAttributeValue(CAMERA, "MotionPhoto");
            if (flag != null) motion = flag;
            if ("1".equals(xml.getAttributeValue(CAMERA, "MicroVideo"))) {
                microVideoLength = number(xml.getAttributeValue(CAMERA, "MicroVideoOffset"));
            }
            if (CONTAINER.equals(xml.getNamespace()) && "Directory".equals(xml.getName())) {
                directoryDepth = xml.getDepth();
            }
            if (directoryDepth >= 0) {
                String semantic = xml.getAttributeValue(ITEM, "Semantic");
                if (semantic != null) {
                    items.add(new MotionItem(semantic, xml.getAttributeValue(ITEM, "Mime"),
                            number(xml.getAttributeValue(ITEM, "Length")),
                            number(xml.getAttributeValue(ITEM, "Padding"))));
                }
            }
        }

        if (motion == null && microVideoLength > 0) {
            long offset = fileLength - microVideoLength;
            return offset >= xmpEnd && microVideoLength >= 16
                    ? new LivePhoto(photo, offset, microVideoLength) : null;
        }
        if (!"1".equals(motion)) return null;
        long end = fileLength;
        for (int i = items.size() - 1; i > 0; i--) {
            MotionItem item = items.get(i);
            if (item.padding > end - xmpEnd || item.length > end - item.padding - xmpEnd) return null;
            end -= item.padding;
            long offset = end - item.length;
            if (item.length >= 16 && "MotionPhoto".equals(item.semantic) && "video/mp4".equals(item.mime)) {
                return new LivePhoto(photo, offset, item.length);
            }
            end = offset;
        }
        return null;
    }

    private static long number(String value) {
        return value == null ? 0 : Math.max(0L, Long.parseLong(value));
    }

    private static final class MotionItem {
        final String semantic;
        final String mime;
        final long length;
        final long padding;

        MotionItem(String semantic, String mime, long length, long padding) {
            this.semantic = semantic;
            this.mime = mime;
            this.length = length;
            this.padding = padding;
        }
    }
}
