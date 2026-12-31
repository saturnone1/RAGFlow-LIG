import { PropsWithChildren } from 'react';
import { useTranslation } from 'react-i18next';
import { BrandLockup, BrandSignature } from './brand-logo';
import { BrandVideo } from './brand-video';
import { LIG_BRAND, localizedBrandCopy } from './config';

export function BrandLoginShell({ children }: PropsWithChildren) {
  const { i18n, t } = useTranslation();
  const productName = localizedBrandCopy(
    i18n.language,
    LIG_BRAND.localizedProductName,
  );
  const tagline = localizedBrandCopy(i18n.language, LIG_BRAND.tagline);

  return (
    <main className="lig-login-shell">
      <section className="lig-login-visual" aria-label={LIG_BRAND.productName}>
        <BrandVideo className="lig-login-media" />
        <div className="lig-login-shade" />
        <div className="lig-login-brand">
          <BrandLockup />
        </div>
        <div className="lig-login-visual-content">
          <p className="lig-login-kicker">
            {t('controls.secureKnowledgePlatform')}
          </p>
          <h1>{productName}</h1>
          <p className="lig-login-tagline">{tagline}</p>
        </div>
      </section>

      <section className="lig-login-form-panel">
        <div className="lig-login-mobile-brand">
          <BrandLockup />
        </div>
        <div className="lig-login-form-wrap">{children}</div>
        <footer className="lig-login-footer">
          <div className="lig-login-corporate-signature">
            <BrandSignature className="lig-logo-light" />
            <BrandSignature inverse className="lig-logo-dark" />
          </div>
          <div className="lig-login-attribution">
            <p>© LIG Defense &amp; Aerospace. All rights reserved.</p>
            <p>Powered by RAGFlow</p>
          </div>
        </footer>
      </section>
    </main>
  );
}
