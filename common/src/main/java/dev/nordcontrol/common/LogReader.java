package dev.nordcontrol.common;

import com.google.gson.JsonArray;
import com.google.gson.JsonObject;

import java.io.IOException;
import java.io.RandomAccessFile;
import java.nio.ByteBuffer;
import java.nio.charset.CharsetDecoder;
import java.util.Arrays;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayDeque;
import java.util.Locale;
import java.util.regex.Pattern;

final class LogReader {
    private static final Pattern IPV4 =
            Pattern.compile("(?<![\\d.])(?:\\d{1,3}\\.){3}\\d{1,3}(?![\\d.])");

    static JsonObject read(Path serverDirectory, int requested, int maximum, boolean errorsOnly)
            throws IOException {
        int count = Math.max(1, Math.min(requested, maximum));
        Path logs =
                serverDirectory
                        .toAbsolutePath()
                        .normalize()
                        .resolve("logs")
                        .resolve("latest.log")
                        .normalize();
        Path allowedRoot = serverDirectory.toAbsolutePath().normalize();
        if (!logs.startsWith(allowedRoot))
            throw new IOException("Resolved log path escaped the server directory");
        ArrayDeque<String> tail = new ArrayDeque<>(count);
        if (Files.exists(logs)) {
            try (var file = new RandomAccessFile(logs.toFile(), "r")) {
                new Tail(tail, count, errorsOnly).read(file);
            }
        }
        JsonArray result = new JsonArray();
        tail.forEach(line -> result.add(IPV4.matcher(line).replaceAll("<ip>")));
        JsonObject object = new JsonObject();
        object.addProperty("source", "logs/latest.log");
        object.addProperty("errorsOnly", errorsOnly);
        object.add("lines", result);
        return object;
    }

    // Newlines are single bytes in UTF-8. Decode only complete lines, including
    // when a block boundary splits a multibyte character or a CRLF pair.
    private static final class Tail {
        private final ArrayDeque<String> lines;
        private final int limit;
        private final boolean errorsOnly;
        private final CharsetDecoder decoder = StandardCharsets.UTF_8.newDecoder();
        private final ArrayDeque<byte[]> fragments = new ArrayDeque<>();
        private int pending;
        private boolean atEnd = true;
        private boolean afterLf;

        Tail(ArrayDeque<String> lines, int limit, boolean errorsOnly) {
            this.lines = lines;
            this.limit = limit;
            this.errorsOnly = errorsOnly;
        }

        void read(RandomAccessFile file) throws IOException {
            byte[] block = new byte[16384];
            long position = file.length();
            while (position > 0 && lines.size() < limit) {
                int length = (int) Math.min(position, block.length);
                position -= length;
                file.seek(position);
                file.readFully(block, 0, length);
                scan(block, length, position == 0);
            }
        }

        private void scan(byte[] block, int end, boolean first) throws IOException {
            for (int i = end - 1; i >= 0; i--) {
                byte b = block[i];
                boolean crlf = afterLf && b == '\r';
                afterLf = b == '\n';
                if (b != '\r' && b != '\n') {
                    atEnd = false;
                    continue;
                }
                if (!atEnd && !crlf) accept(block, i + 1, end);
                if (lines.size() == limit) return;
                atEnd = false;
                end = i;
            }
            if (first) accept(block, 0, end);
            else if (end > 0) {
                fragments.addFirst(Arrays.copyOf(block, end));
                pending += end;
            }
        }

        private void accept(byte[] bytes, int start, int end) throws IOException {
            ByteBuffer data = ByteBuffer.wrap(bytes, start, end - start);
            if (pending > 0) {
                ByteBuffer joined = ByteBuffer.allocate(data.remaining() + pending);
                joined.put(data);
                while (!fragments.isEmpty()) joined.put(fragments.removeFirst());
                pending = 0;
                data = joined.flip();
            }
            String line = decoder.decode(data).toString();
            if (!errorsOnly || isError(line)) lines.addFirst(line);
        }
    }

    private static boolean isError(String line) {
        String lower = line.toLowerCase(Locale.ROOT);
        return lower.contains("error")
                || lower.contains("exception")
                || lower.contains("severe")
                || lower.contains("warn");
    }
}
