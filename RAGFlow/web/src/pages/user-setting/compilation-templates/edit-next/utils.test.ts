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

import { AgentQuery } from '@/constants/agent';
import { sortSectionNames } from '@/components/compilation-template-group/utils';
import { AgentListItemType } from '@/interfaces/database/agent';
import { Routes } from '@/routes';
import { resolveAgentsUrl } from './utils';

describe('sortSectionNames', () => {
  it('prioritizes known sections and preserves other sections and duplicates', () => {
    expect(
      sortSectionNames([
        'claim',
        'relation',
        'claim',
        'entity',
        'concept',
        'claim',
      ]),
    ).toEqual(['entity', 'relation', 'claim', 'claim', 'concept', 'claim']);
  });
});

describe('resolveAgentsUrl', () => {
  it.each([null, '', 'datasets'])(
    'returns the plain route for %s',
    (source) => {
      expect(resolveAgentsUrl(source)).toBe(Routes.Agents);
    },
  );

  it('returns to the compilation template tab from the agents page', () => {
    const url = new URL(resolveAgentsUrl('agents'), 'http://localhost');
    expect(url.pathname).toBe(Routes.Agents);
    expect(url.searchParams.get(AgentQuery.CanvasCategory)).toBe(
      AgentListItemType.CompilationTemplateGroup,
    );
  });
});
