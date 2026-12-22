// @vitest-environment node
import { describe, expect, it } from 'vitest';
import { detectPlatform } from '../src/lib/platform';

const IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1';
const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15';
const ANDROID = 'Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Mobile Safari/537.36';
const ANDROID_TV = 'Mozilla/5.0 (Linux; Android 12; BRAVIA 4K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36';
const WINDOWS = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36';

describe('detectPlatform', () => {
  it('recognises the four platforms with install steps', () => {
    expect(detectPlatform(IPHONE)).toBe('ios');
    expect(detectPlatform(MAC)).toBe('mac');
    expect(detectPlatform(ANDROID)).toBe('android');
    expect(detectPlatform(WINDOWS)).toBe('windows');
  });

  it('treats a Mac with a touch screen as an iPad asking for the desktop site', () => {
    expect(detectPlatform(MAC, 5)).toBe('ios');
    expect(detectPlatform(MAC, 0)).toBe('mac');
  });

  it('sends an Android TV to the Android steps, which end in its own note', () => {
    expect(detectPlatform(ANDROID_TV)).toBe('android');
  });

  it('falls back to other', () => {
    expect(detectPlatform('Mozilla/5.0 (X11; Linux x86_64) Firefox/133.0')).toBe('other');
    expect(detectPlatform('')).toBe('other');
  });
});
