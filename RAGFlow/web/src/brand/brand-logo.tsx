import { LIG_BRAND } from './config';

export function BrandSignature({
  inverse = false,
  className = '',
}: {
  inverse?: boolean;
  className?: string;
}) {
  return (
    <img
      src={inverse ? LIG_BRAND.signatureWhite : LIG_BRAND.signatureBlue}
      alt="LIG Defense & Aerospace"
      className={className}
    />
  );
}

export function BrandMark({
  className = '',
}: {
  className?: string;
} = {}) {
  return (
    <span
      className={`lig-brand-mark ${className}`}
      role="img"
      aria-label={LIG_BRAND.productName}
    >
      <img src={LIG_BRAND.mark} alt="" className="lig-logo-light" />
      <img src={LIG_BRAND.markInverse} alt="" className="lig-logo-dark" />
    </span>
  );
}

export function BrandLockup({ className = '' }: { className?: string }) {
  return (
    <span className={`lig-brand-lockup ${className}`}>
      <span className="lig-brand-mark" aria-hidden="true">
        <img src={LIG_BRAND.mark} alt="" className="lig-logo-light" />
        <img src={LIG_BRAND.markInverse} alt="" className="lig-logo-dark" />
      </span>
      <span className="lig-brand-wordmark">{LIG_BRAND.wordmark}</span>
    </span>
  );
}
