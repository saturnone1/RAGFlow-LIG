/*
 *  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
 *
 *  Licensed under the Apache License, Version 2.0 (the "License");
 *  you may not use this file except in compliance with the License.
 *  You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 *  Unless required by applicable law or agreed to in writing, software
 *  distributed under the License is distributed on an "AS IS" BASIS,
 *  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 *  See the License for the specific language governing permissions and
 *  limitations under the License.
 */

import { render, screen } from '@testing-library/react';
import SearchHome from './search-home';

jest.mock('i18next', () => ({
  __esModule: true,
  default: { t: (key: string) => key },
}));
jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
jest.mock('@/hooks/use-auto-resize-textarea', () => ({
  useAutoResizeTextarea: () => false,
}));
jest.mock('@/components/spotlight', () => ({
  __esModule: true,
  default: () => <div data-testid="mock-spotlight" />,
}));

function renderSearchHome(showLogo: boolean) {
  return render(
    <SearchHome
      isSearching={false}
      setIsSearching={jest.fn()}
      searchText=""
      setSearchText={jest.fn()}
      showLogo={showLogo}
    />,
  );
}

describe('SearchHome branding', () => {
  it('keeps the welcome frame while hiding the internal detail logo', () => {
    renderSearchHome(false);

    expect(
      screen.queryByRole('heading', { name: 'ALETHEIA' }),
    ).not.toBeInTheDocument();
    expect(screen.getByText('controls.hiThere')).toBeInTheDocument();
    expect(
      screen.getByPlaceholderText('search.searchGreeting'),
    ).toBeInTheDocument();
    expect(
      screen.getByText('controls.hiThere').parentElement?.parentElement,
    ).toHaveClass('border', 'min-h-[240px]');
  });

  it('keeps the logo by default for the public share page', () => {
    render(
      <SearchHome
        isSearching={false}
        setIsSearching={jest.fn()}
        searchText=""
        setSearchText={jest.fn()}
      />,
    );

    expect(
      screen.getByRole('heading', { name: 'ALETHEIA' }),
    ).toBeInTheDocument();
  });
});
