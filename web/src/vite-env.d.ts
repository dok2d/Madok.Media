/// <reference types="svelte" />
/// <reference types="vite/client" />

// Butterchurn (MilkDrop WebGL port) ships no TypeScript types.
declare module 'butterchurn' {
  const butterchurn: {
    createVisualizer(
      ctx: AudioContext,
      canvas: HTMLCanvasElement,
      opts: { width: number; height: number; pixelRatio?: number },
    ): {
      connectAudio(n: AudioNode): void;
      loadPreset(p: unknown, blend: number): void;
      setRendererSize(w: number, h: number): void;
      render(): void;
    };
  };
  export default butterchurn;
}
declare module 'butterchurn-presets' {
  const presets: { getPresets(): Record<string, unknown> };
  export default presets;
}
