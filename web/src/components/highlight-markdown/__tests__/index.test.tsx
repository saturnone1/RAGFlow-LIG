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

import { render } from '@testing-library/react';
import React from 'react';

import HighLightMarkdown from '..';

// Exercise the actual Markdown -> raw HAST -> sanitizer -> KaTeX pipeline.

jest.mock('react-syntax-highlighter', () => ({
  Prism: ({ children }: any) => {
    const react = jest.requireActual('react');
    return react.createElement('pre', null, children);
  },
}));

jest.mock('react-syntax-highlighter/dist/esm/styles/prism', () => ({
  oneDark: {},
  oneLight: {},
}));

jest.mock('../../theme-provider', () => ({
  useIsDarkTheme: () => false,
}));

describe('HighLightMarkdown', () => {
  it('sanitizes unsafe html before rendering', () => {
    const { container } = render(
      React.createElement(
        HighLightMarkdown,
        null,
        'hello <img src=x onerror="alert(1)" /><script>alert(1)</script><b>safe</b>',
      ),
    );

    // Safe HTML remains real HTML, rather than being escaped by a mock.
    expect(container.querySelector('b')?.textContent).toBe('safe');

    expect(container.querySelector('script')).toBeNull();

    // Event handlers cannot survive sanitization.
    const imgs = container.querySelectorAll('img');
    imgs.forEach((img) => {
      expect(img.getAttribute('onerror')).toBeNull();
    });
  });

  it('strips html encoded as entities (preprocessLaTeX bypass)', () => {
    // preprocessLaTeX() decodes &lt;/&gt;/&amp; back to raw HTML before
    // rehypeRaw runs. Sanitization must occur AFTER preprocessLaTeX, so
    // a payload delivered as &lt;img onerror=...&gt; cannot survive.
    const { container } = render(
      React.createElement(
        HighLightMarkdown,
        null,
        '&lt;img src=x onerror="alert(1)" /&gt;&lt;script&gt;alert(1)&lt;/script&gt;safe',
      ),
    );

    // <script> entirely removed.
    expect(container.querySelector('script')).toBeNull();
    // <img> kept (allowed by default profile) but onerror must be stripped.
    container.querySelectorAll('img').forEach((img) => {
      expect(img.getAttribute('onerror')).toBeNull();
    });
    // The literal word "safe" should still be visible.
    expect(container.textContent).toContain('safe');
  });

  it('removes unsafe links while preserving rendered math and safe links', () => {
    const { container } = render(
      <HighLightMarkdown>
        {String.raw`[unsafe](javascript:alert%281%29) [safe](https://example.com) \(x < y\)`}
      </HighLightMarkdown>,
    );
    expect(container.querySelector('a[href^="javascript:"]')).toBeNull();
    expect(
      container.querySelector('a[href="https://example.com"]'),
    ).not.toBeNull();
    expect(container.querySelector('.katex')).not.toBeNull();
  });
});
