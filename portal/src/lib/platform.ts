export type Platform = 'ios' | 'mac' | 'android' | 'windows' | 'other';

/**
 * Guesses which device the page is open on, to open its install steps first. A guess only: every platform's steps
 * stay on the page.
 *
 * iPadOS Safari asks for desktop sites and reports a Mac, so a Mac with a touch screen is an iPad.
 */
export function detectPlatform(userAgent: string, maxTouchPoints = 0): Platform {
  if (/iPhone|iPad|iPod/.test(userAgent)) return 'ios';
  if (/Android/.test(userAgent)) return 'android';
  if (/Windows/.test(userAgent)) return 'windows';
  if (/Macintosh|Mac OS X/.test(userAgent)) return maxTouchPoints > 1 ? 'ios' : 'mac';
  return 'other';
}
