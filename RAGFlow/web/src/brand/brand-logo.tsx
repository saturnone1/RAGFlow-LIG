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
// The signature is a wide wordmark; the sidebar slot is square, so only its
// leading "LIG" lettering is shown and the full name is the accessible label.
export function BrandMark() {
  return (
    <span
      className="lig-brand-mark"
      role="img"
      aria-label={LIG_BRAND.productName}
    >
      <img src={LIG_BRAND.signatureBlue} alt="" className="lig-logo-light" />
      <img src={LIG_BRAND.signatureWhite} alt="" className="lig-logo-dark" />
    </span>
  );
}
