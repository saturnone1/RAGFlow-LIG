export const LIG_BRAND = {
  productName: 'Aletheia',
  localizedProductName: {
    ko: '알레테이아',
    en: 'Aletheia',
  },
  wordmark: 'ALETHEIA',
  primary: '#002F6D',
  secondary: '#D0D3D4',
  mark: '/brand/aletheia-mark.svg',
  markInverse: '/brand/aletheia-mark-inverse.svg',
  icon: '/brand/aletheia-icon.svg',
  signatureBlue: '/brand/lig-signature-blue.png',
  signatureWhite: '/brand/lig-signature-white.png',
  heroVideo: '/brand/company-hero.mp4',
  heroPoster: '/brand/company-hero-poster.jpg',
  tagline: {
    ko: '신뢰할 수 있는 사내 지식을 하나로 연결합니다',
    en: 'Connect trusted knowledge. Accelerate decisions.',
  },
} as const;

export function localizedBrandCopy(
  language: string | undefined,
  copy: { ko: string; en: string },
) {
  return language?.toLowerCase().startsWith('ko') ? copy.ko : copy.en;
}
