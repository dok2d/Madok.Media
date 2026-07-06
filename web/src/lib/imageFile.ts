// normalizeImage re-encodes exotic raster formats to JPEG in the browser.
// Browsers decode far more than the server (extended VP8X WebP, AVIF…), so a
// canvas round-trip turns "decode cover image: webp: non-Alpha VP8X is not
// implemented" into a plain JPEG upload. JPEG/PNG/GIF pass through untouched
// (GIF keeps animation for avatars, PNG keeps alpha).
export async function normalizeImage(file: File): Promise<File> {
  if (['image/jpeg', 'image/png', 'image/gif'].includes(file.type)) return file;
  try {
    const bmp = await createImageBitmap(file);
    const canvas = document.createElement('canvas');
    canvas.width = bmp.width;
    canvas.height = bmp.height;
    canvas.getContext('2d')!.drawImage(bmp, 0, 0);
    bmp.close();
    const blob = await new Promise<Blob | null>((res) => canvas.toBlob(res, 'image/jpeg', 0.92));
    if (!blob) return file;
    const name = (file.name || 'image').replace(/\.[a-z0-9]+$/i, '') + '.jpg';
    return new File([blob], name, { type: 'image/jpeg' });
  } catch {
    return file; // the server may still manage the original
  }
}
