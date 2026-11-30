import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ACCEPTED_IMAGE_TYPES, toUploadableImage } from './image-upload';

// jsdom ships neither createImageBitmap nor a canvas backend, so both are
// stood in for: the rule under test is which branch runs, not the pixels.
const close = vi.fn();
let drawn: { width: number; height: number } | null = null;
let blob: Blob | null = new Blob(['jpeg'], { type: 'image/jpeg' });

function stubBitmap(width: number, height: number) {
  vi.stubGlobal(
    'createImageBitmap',
    vi.fn().mockResolvedValue({ width, height, close }),
  );
}

function file(name: string, type: string, bytes = 'x') {
  return new File([bytes], name, { type });
}

beforeEach(() => {
  drawn = null;
  blob = new Blob(['jpeg'], { type: 'image/jpeg' });
  close.mockClear();
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({
    fillStyle: '',
    fillRect: vi.fn(),
    drawImage: vi.fn(),
  } as unknown as CanvasRenderingContext2D);
  vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation(function (
    this: HTMLCanvasElement,
    cb: BlobCallback,
  ) {
    drawn = { width: this.width, height: this.height };
    cb(blob);
  });
});

describe('ACCEPTED_IMAGE_TYPES', () => {
  it('names the three types instead of image/*, which makes iOS hand over HEIC', () => {
    expect(ACCEPTED_IMAGE_TYPES).toBe('image/jpeg,image/png,image/webp');
  });
});

describe('toUploadableImage', () => {
  it('caps the longest edge at 1600px and re-encodes as JPEG', async () => {
    stubBitmap(4000, 3000);
    const out = await toUploadableImage(file('big.heic', 'image/heic'));
    expect(drawn).toEqual({ width: 1600, height: 1200 });
    expect(out.type).toBe('image/jpeg');
    expect(out.name).toBe('big.jpg');
    expect(close).toHaveBeenCalled();
  });

  it('scales by the longest edge whichever way round the photo is', async () => {
    stubBitmap(1200, 2400);
    await toUploadableImage(file('tall.png', 'image/png'));
    expect(drawn).toEqual({ width: 800, height: 1600 });
  });

  it('sends an already-small accepted file untouched rather than re-encoding it', async () => {
    stubBitmap(800, 600);
    const original = file('small.png', 'image/png');
    expect(await toUploadableImage(original)).toBe(original);
    expect(drawn).toBeNull();
  });

  it('matches the accepted types case-insensitively', async () => {
    stubBitmap(800, 600);
    const original = file('shouty.JPG', 'IMAGE/JPEG');
    expect(await toUploadableImage(original)).toBe(original);
  });

  it('converts an accepted file that is merely too large', async () => {
    stubBitmap(3200, 3200);
    const out = await toUploadableImage(file('huge.jpg', 'image/jpeg'));
    expect(drawn).toEqual({ width: 1600, height: 1600 });
    expect(out.type).toBe('image/jpeg');
  });

  it('lets an undecodable but accepted file through at full size', async () => {
    vi.stubGlobal(
      'createImageBitmap',
      vi.fn().mockRejectedValue(new Error('x')),
    );
    const original = file('odd.webp', 'image/webp');
    expect(await toUploadableImage(original)).toBe(original);
  });

  it('fails an undecodable HEIC by name, while the item is still on screen', async () => {
    vi.stubGlobal(
      'createImageBitmap',
      vi.fn().mockRejectedValue(new Error('x')),
    );
    await expect(
      toUploadableImage(file('IMG_1.heic', 'image/heic')),
    ).rejects.toThrow(
      '"IMG_1.heic" is not a JPEG, PNG or WebP and this device cannot convert it',
    );
  });

  it('reports a failed encode rather than uploading nothing', async () => {
    stubBitmap(4000, 3000);
    blob = null;
    await expect(
      toUploadableImage(file('big.heic', 'image/heic')),
    ).rejects.toThrow('Could not convert "big.heic" for upload');
  });
});
