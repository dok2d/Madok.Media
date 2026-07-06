/// <reference types="svelte" />
/// <reference types="vite/client" />

// Injected by vite.config.ts `define` — frontend build timestamp.
declare const __BUILD_TS__: string;

// Butterchurn v3 (MilkDrop → WebAssembly) ships no TypeScript types.
declare module 'butterchurn' {
  const butterchurn: {
    createVisualizer(
      ctx: AudioContext,
      canvas: HTMLCanvasElement,
      opts: { width: number; height: number; pixelRatio?: number },
    ): {
      connectAudio(n: AudioNode): void;
      loadPreset(p: unknown, blend: number): Promise<void>;
      setRendererSize(w: number, h: number): void;
      render(): void;
    };
  };
  export default butterchurn;
}
declare module 'butterchurn-presets' {
  // v3: the default export IS the presets record (v2 had .getPresets()).
  const presets: Record<string, unknown>;
  export default presets;
}
