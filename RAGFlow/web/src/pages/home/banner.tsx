import { BrandSignature } from '@/brand/brand-logo';
import { LIG_BRAND } from '@/brand/config';
import { useTranslation } from 'react-i18next';
import { BannerCarousel } from './banner-carousel';

export function NextBanner() {
  const { t, i18n } = useTranslation();

  return (
    <div className="space-y-6">
      <div className="h-6">
        <BrandSignature className="h-full w-auto lig-logo-light" />
        <BrandSignature inverse className="h-full w-auto lig-logo-dark" />
      </div>
      <h1
        className="text-5xl leading-normal text-left"
        dir={i18n.language?.startsWith('ar') ? 'rtl' : 'ltr'}
      >
        <span className="font-normal text-text-primary">
          {t('header.welcome')}{' '}
        </span>
        <span className="bg-accent-gradient bg-clip-text font-bold text-transparent">
          {LIG_BRAND.productName}
        </span>
      </h1>
      <BannerCarousel />
    </div>
  );
}
