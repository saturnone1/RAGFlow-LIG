import { render, screen } from '@testing-library/react';
import { NextBanner } from './banner';

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
    i18n: { language: 'en' },
  }),
}));

describe('NextBanner', () => {
  it('shows the LIG product name and signature in the upstream heading', () => {
    render(<NextBanner />);

    expect(
      screen.getByRole('heading', { name: /LIG AI Knowledge Hub/ }),
    ).toBeInTheDocument();
    expect(
      screen.getAllByAltText('LIG Defense & Aerospace').length,
    ).toBeGreaterThan(0);
  });
});
