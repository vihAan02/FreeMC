// A stand-in for a Fabric server, for tests only. A real one won't run until
// someone accepts Minecraft's EULA, and that's for the server's owner to do.
// This one contains no Minecraft code. It copies the outside of a server: the
// console lines, the files it writes, the status answer and a clean stop.
import java.io.*;
import java.net.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.time.*;
import java.time.format.DateTimeFormatter;
import java.util.*;
import java.util.regex.*;
import java.util.zip.GZIPOutputStream;

public class StandIn {
    static final Path DIR = Path.of(".");
    static PrintWriter log;
    static final Properties props = new Properties();
    static final Map<String, List<String>> lists = new LinkedHashMap<>();
    static final Set<String> online = new LinkedHashSet<>();
    static volatile boolean stopped;
    static final Path TASK = DIR.resolve("config/chunky/tasks/overworld"); // stays until its map is done, over restarts too
    static boolean chunky, chunkyRuns, chunkyAsks;
    static int radius = 500;

    static synchronized void out(String thread, String level, String msg) {
        String l = "[" + LocalTime.now().format(DateTimeFormatter.ofPattern("HH:mm:ss")) + "] [" + thread + "/" + level + "]: " + msg;
        System.out.println(l);
        log.println(l);
    }
    static void say(String msg) { out("Server thread", "INFO", msg); }

    static void saveProps() throws IOException {
        try (var w = Files.newOutputStream(DIR.resolve("server.properties"))) { props.store(w, "Minecraft server properties"); }
    }
    static void saveList(String file) throws IOException {
        var b = new StringBuilder("[");
        for (String n : lists.get(file)) {
            if (b.length() > 1) b.append(',');
            String key = file.equals("banned-ips.json") ? "ip" : "name";
            b.append("\n  {\n    \"uuid\": \"").append(UUID.nameUUIDFromBytes(n.getBytes())).append("\",\n    \"").append(key).append("\": \"").append(n.split("\t")[0]).append("\"");
            if (file.startsWith("banned")) b.append(",\n    \"created\": \"2026-12-24 20:00:00 +0000\",\n    \"source\": \"Server\",\n    \"expires\": \"forever\",\n    \"reason\": \"").append(n.contains("\t") ? n.split("\t")[1] : "Banned by an operator.").append("\"");
            if (file.equals("ops.json")) b.append(",\n    \"level\": 4,\n    \"bypassesPlayerLimit\": false");
            b.append("\n  }");
        }
        Files.writeString(DIR.resolve(file), b.append("\n]").toString());
    }
    static void loadList(String file) throws IOException {
        var out = new ArrayList<String>();
        var p = DIR.resolve(file);
        if (Files.exists(p)) {
            var m = Pattern.compile("\"(?:name|ip)\": \"([^\"]+)\"").matcher(Files.readString(p));
            while (m.find()) out.add(m.group(1));
        }
        lists.put(file, out);
    }
    static boolean has(String f, String n) { return lists.get(f).stream().anyMatch(x -> x.split("\t")[0].equalsIgnoreCase(n)); }
    static void change(String file, String name, String reason, boolean add, String yes, String no) throws IOException {
        if (has(file, name) == add) { say(no); return; }
        if (add) lists.get(file).add(reason.isEmpty() ? name : name + "\t" + reason); else lists.get(file).removeIf(x -> x.split("\t")[0].equalsIgnoreCase(name));
        saveList(file);
        say(yes);
    }
    static void leave(String n, String why) {
        if (online.remove(n)) { say(n + " lost connection: " + why); say(n + " left the game"); }
    }

    // The commands of the mod Chunky. The words are this stand-in's own.
    static void chunky(String what, String n) throws IOException {
        switch (what) {
            case "radius" -> { radius = Integer.parseInt(n); say("[Chunky] Radius changed to " + radius + "."); }
            case "start" -> { if (chunkyAsks = Files.exists(TASK)) say("[Chunky] There's an unfinished task. Start over with: chunky confirm"); else chunkyStarts(); }
            case "confirm" -> { if (chunkyAsks) chunkyStarts(); else say("[Chunky] There is nothing to confirm."); chunkyAsks = false; }
            case "progress" -> say(chunkyRuns ? "[Chunky] Task running for minecraft:overworld with radius " + radius + ". 7% done." : "[Chunky] There are no tasks running.");
        }
    }
    static void chunkyStarts() throws IOException {
        Files.createDirectories(TASK.getParent());
        Files.writeString(TASK, "radius=" + radius);
        chunkyRuns = true;
        say("[Chunky] Task started for minecraft:overworld with radius " + radius + ".");
    }
    static void unknown(String line) { say("Unknown or incomplete command, see below for error\n" + line + "<--[HERE]"); }

    static void command(String line) throws Exception {
        String[] a = line.trim().split("\\s+", 3);
        String n = a.length > 1 ? a[1] : "", rest = a.length > 2 ? a[2] : "";
        switch (a[0]) {
            case "" -> {}
            case "stop" -> { say("Stopping the server"); System.exit(0); }
            case "save-off" -> say("Automatic saving is now disabled");
            case "save-on" -> say("Automatic saving is now enabled");
            case "save-all" -> { say("Saving the game (this may take a moment!)"); Thread.sleep(150); say("Saved the game"); }
            case "say" -> say("[Server] " + line.trim().substring(3).trim());
            case "list" -> say("There are " + online.size() + " of a max of " + props.getProperty("max-players") + " players online: " + String.join(", ", online));
            case "whitelist" -> {
                switch (n) {
                    case "on", "off" -> { props.setProperty("white-list", String.valueOf(n.equals("on"))); saveProps(); say("Whitelist is now turned " + n); }
                    case "add" -> { if (rest.startsWith("Nobody")) say("That player does not exist"); else change("whitelist.json", rest, "", true, "Added " + rest + " to the whitelist", "Player is already whitelisted"); }
                    case "remove" -> change("whitelist.json", rest, "", false, "Removed " + rest + " from the whitelist", "Player is not whitelisted");
                }
            }
            case "op" -> change("ops.json", n, "", true, "Made " + n + " a server operator", "Nothing changed. The player already is an operator");
            case "deop" -> change("ops.json", n, "", false, "Made " + n + " no longer a server operator", "Nothing changed. The player is not an operator");
            case "ban" -> { change("banned-players.json", n, rest, true, "Banned " + n + ": " + (rest.isEmpty() ? "Banned by an operator." : rest), "Nothing changed. The player is already banned"); leave(n, "You are banned from this server"); }
            case "pardon" -> change("banned-players.json", n, "", false, "Unbanned " + n, "Nothing changed. The player isn't banned");
            case "ban-ip" -> change("banned-ips.json", n, rest, true, "Banned IP " + n + ": " + rest, "Nothing changed. That IP is already banned");
            case "pardon-ip" -> change("banned-ips.json", n, "", false, "Unbanned IP " + n, "Nothing changed. That IP isn't banned");
            case "kick" -> { if (online.contains(n)) { say("Kicked " + n + ": " + (rest.isEmpty() ? "Kicked by an operator" : rest)); leave(n, "Kicked by an operator"); } else say("No player was found"); }
            case "tell" -> say(online.contains(n) ? "You whisper to " + n + ": " + rest : "No player was found");
            case "gamemode" -> say("Set " + rest + "'s game mode to " + n + " Mode");
            case "tick" -> { say("The game is running normally"); out("Server thread", "INFO", "Target tick rate: 20.0 per second.\nAverage time per tick: 7.4ms (Target: 50.0ms)"); }
            case "chunky" -> { if (chunky) chunky(n, rest); else unknown(line); }
            case "fake" -> {
                switch (n) {
                    case "join" -> { online.add(rest); say(rest + "[/203.0.113.9:51234] logged in with entity id 42 at (0.5, 64.0, 0.5)"); say(rest + " joined the game"); }
                    case "leave" -> leave(rest, "Disconnected");
                    case "chat" -> { var p = rest.split(" ", 2); say("<" + p[0] + "> " + p[1]); }
                    case "raw" -> { System.out.println(rest); log.println(rest); }
                    case "midnight" -> { // the log starts over, and the server goes on
                        try {
                            log.close(); Files.move(DIR.resolve("logs/latest.log"), DIR.resolve("logs/midnight.log"), StandardCopyOption.REPLACE_EXISTING);
                            log = new PrintWriter(new FileWriter("logs/latest.log"), true);
                        } catch (IOException e) { throw new UncheckedIOException(e); }
                        say("ThreadedAnvilChunkStorage (world): All chunks are saved");
                    }
                    case "lag" -> out("Server thread", "WARN", "Can't keep up! Is the server overloaded? Running 2345ms or 46 ticks behind");
                    case "error" -> out("Server thread", "ERROR", "Encountered an unexpected exception\njava.lang.NullPointerException: something was null\n\tat net.example.Mod.tick(Mod.java:12)");
                    case "crash" -> { out("Server thread", "ERROR", "This crash report has been saved to: crash-reports/crash.txt"); Runtime.getRuntime().halt(1); }
                    case "hang" -> hang = true;
                }
            }
            default -> unknown(line);
        }
    }
    static volatile boolean hang;

    static int readVar(DataInputStream in) throws IOException { int v = 0; for (int i = 0; i < 5; i++) { int b = in.readUnsignedByte(); v |= (b & 127) << 7 * i; if ((b & 128) == 0) return v; } throw new IOException(); }
    static void var(ByteArrayOutputStream o, int v) { while ((v & ~127) != 0) { o.write(v & 127 | 128); v >>>= 7; } o.write(v); }

    static void status(Socket s) {
        try (s) {
            s.setSoTimeout(5000);
            var in = new DataInputStream(new BufferedInputStream(s.getInputStream()));
            in.readFully(new byte[readVar(in)]);
            in.readFully(new byte[readVar(in)]);
            if (hang) { Thread.sleep(60000); return; }
            var sample = new StringJoiner(",");
            for (String n : online) sample.add("{\"name\":\"" + n + "\",\"id\":\"" + UUID.nameUUIDFromBytes(n.getBytes()) + "\"}");
            byte[] j = ("{\"version\":{\"name\":\"26.4.1\",\"protocol\":800},\"players\":{\"max\":" + props.getProperty("max-players") + ",\"online\":" + online.size() + ",\"sample\":[" + sample + "]},\"description\":\"A test\"}").getBytes(StandardCharsets.UTF_8);
            var body = new ByteArrayOutputStream(); body.write(0); var(body, j.length); body.write(j);
            var all = new ByteArrayOutputStream(); var(all, body.size()); body.writeTo(all);
            s.getOutputStream().write(all.toByteArray()); s.getOutputStream().flush();
            in.read();
        } catch (Exception e) { /* the caller hung up */ }
    }

    public static void main(String[] args) throws Exception {
        Files.createDirectories(DIR.resolve("logs"));
        var latest = DIR.resolve("logs/latest.log");
        if (Files.exists(latest)) {
            for (int i = 1; ; i++) {
                var old = DIR.resolve("logs/" + LocalDate.now() + "-" + i + ".log.gz");
                if (Files.exists(old)) continue;
                try (var z = new GZIPOutputStream(Files.newOutputStream(old))) { Files.copy(latest, z); }
                Files.delete(latest);
                break;
            }
        }
        log = new PrintWriter(new FileWriter(latest.toFile()), true);
        out("main", "INFO", "Loading Minecraft 26.4.1 with Fabric Loader 0.20.1");
        Thread.sleep(Long.getLong("standin.load", 1500));
        props.putAll(Map.of("white-list", "true"));
        props.putAll(Map.of("level-name", "world", "max-players", "5", "server-port", "25565", "motd", "Sam\u2019s server", "difficulty", "easy", "gamemode", "survival", "pvp", "true", "view-distance", "10", "rcon.password", "not-shown"));
        var f = DIR.resolve("server.properties");
        if (Files.exists(f)) try (var r = Files.newInputStream(f)) { props.load(r); }
        saveProps();
        for (String l : List.of("whitelist.json", "ops.json", "banned-players.json", "banned-ips.json")) { loadList(l); if (!Files.exists(DIR.resolve(l))) saveList(l); }
        // Chunky counts as loaded when its jar has the usual name, so a jar with
        // another name plays one that didn't load.
        try (var mods = Files.newDirectoryStream(DIR.resolve("mods"), "[Cc]hunky*.jar")) { chunky = mods.iterator().hasNext(); } catch (NoSuchFileException e) { }
        say("Preparing level \"" + props.getProperty("level-name") + "\"");
        var world = DIR.resolve(props.getProperty("level-name"));
        Files.createDirectories(world.resolve("region"));
        if (!Files.exists(world.resolve("level.dat")) && props.getProperty("level-seed", "").equals("crash")) { out("Server thread", "ERROR", "Encountered an unexpected exception"); Runtime.getRuntime().halt(1); }
        if (!Files.exists(world.resolve("level.dat"))) { Files.writeString(world.resolve("level.dat"), "seed=" + props.getProperty("level-seed", "")); Files.write(world.resolve("region/r.0.0.mca"), new byte[1 << 20]); }
        out("Server thread", "INFO", "Starting minecraft server version 26.4.1");
        int port = Integer.parseInt(props.getProperty("server-port"));
        out("Server thread", "INFO", "Starting Minecraft server on *:" + port);
        var ss = new ServerSocket(port);
        Runtime.getRuntime().addShutdownHook(new Thread(() -> {
            say("Stopping server"); say("Saving worlds");
            try { Thread.sleep(400); Files.writeString(world.resolve("saved.txt"), Instant.now().toString()); } catch (Exception e) { }
            out("Server thread", "INFO", "ThreadedAnvilChunkStorage (world): All chunks are saved");
        }));
        Thread.ofVirtual().start(() -> { while (true) try { var s = ss.accept(); Thread.ofVirtual().start(() -> status(s)); } catch (IOException e) { return; } });
        say("Done (" + 1.234 + "s)! For help, type \"help\"");
        var in = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
        for (String l; (l = in.readLine()) != null; ) command(l);
        Thread.currentThread().join();
    }
}
