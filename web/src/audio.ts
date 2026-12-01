export const AUDIO_INDEX_URL =
  "https://cdn.amoe.cc/web-static/private/tomyjan-website/nailong/audio/index.json";
const AUDIO_PREFIX =
  "https://cdn.amoe.cc/web-static/private/tomyjan-website/nailong/audio/";
const MAX_DOWNLOADS = 2;

type AudioIndex = { audio?: unknown };

function validAudioURL(value: unknown): value is string {
  return (
    typeof value === "string" &&
    value.startsWith(AUDIO_PREFIX) &&
    /.(?:mp3|ogg|wav|m4a)(?:$|\?)/i.test(value)
  );
}

export class NailongAudioPlayer {
  private readonly audio = new Audio();
  private readonly cached = new Map<string, string>();
  private readonly controllers = new Set<AbortController>();
  private urls: string[] = [];
  private disposed = false;
  private loaded = false;
  private playback = 0;
  private preloadTimer: ReturnType<typeof setTimeout> | undefined;

  constructor(
    private readonly onReady?: () => void,
    private readonly onError?: (message: string) => void,
  ) {
    this.audio.volume = 0.36;
    this.audio.preload = "auto";
  }

  async load() {
    if (this.disposed || this.loaded) return;
    const controller = new AbortController();
    this.controllers.add(controller);
    try {
      const response = await fetch(AUDIO_INDEX_URL, {
        signal: controller.signal,
        priority: "low",
      });
      if (!response.ok) {
        this.report("奶龙音频加载失败，请稍后重试");
        return;
      }
      const index = (await response.json()) as AudioIndex;
      const values = Array.isArray(index.audio) ? index.audio : [];
      this.urls = [...new Set(values.filter(validAudioURL))];
      if (!this.urls.length || this.disposed) {
        if (!this.disposed) this.report("奶龙音频加载失败，请稍后重试");
        return;
      }
      this.loaded = true;
      this.onReady?.();
      this.schedulePreload();
    } catch {
      if (!this.disposed) this.report("奶龙音频加载失败，请稍后重试");
    } finally {
      this.controllers.delete(controller);
    }
  }

  private report(message: string) {
    if (!this.disposed) this.onError?.(message);
  }

  private schedulePreload() {
    // Let the initial page render before downloading the audio collection.
    this.preloadTimer = setTimeout(() => {
      this.preloadTimer = undefined;
      if (!this.disposed) void this.preload();
    }, 5000);
  }

  private async preload() {
    let next = 0;
    const worker = async () => {
      while (!this.disposed) {
        const index = next++;
        if (index >= this.urls.length) return;
        const url = this.urls[index];
        const controller = new AbortController();
        this.controllers.add(controller);
        try {
          const response = await fetch(url, {
            signal: controller.signal,
            priority: "low",
          });
          if (response.ok && !this.disposed)
            this.cached.set(url, URL.createObjectURL(await response.blob()));
        } catch {
          // A later click can still play the original CDN URL.
        } finally {
          this.controllers.delete(controller);
        }
      }
    };
    await Promise.all(
      Array.from({ length: Math.min(MAX_DOWNLOADS, this.urls.length) }, worker),
    );
  }

  play() {
    if (this.disposed || !this.urls.length) return;
    const playback = ++this.playback;
    const url = this.urls[Math.floor(Math.random() * this.urls.length)];
    this.audio.pause();
    this.audio.src = this.cached.get(url) ?? url;
    this.audio.currentTime = 0;
    this.audio.volume = 0.36;
    void this.audio.play().catch(() => {
      // Switching tracks intentionally cancels the previous pending play().
      if (playback === this.playback)
        this.report("奶龙音频播放失败，请稍后重试");
    });
  }

  dispose() {
    if (this.disposed) return;
    this.disposed = true;
    if (this.preloadTimer !== undefined) {
      clearTimeout(this.preloadTimer);
      this.preloadTimer = undefined;
    }
    for (const controller of this.controllers) controller.abort();
    this.controllers.clear();
    this.audio.pause();
    this.audio.removeAttribute("src");
    this.audio.load();
    for (const url of this.cached.values()) URL.revokeObjectURL(url);
    this.cached.clear();
    this.urls = [];
  }
}
