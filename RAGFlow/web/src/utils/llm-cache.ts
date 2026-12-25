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

import { getAuthorization } from './authorization-util';

interface LlmCache {
  data: Record<string, any>;
  timestamp: number;
  identity: string;
}

const CacheDuration = 5 * 60 * 1000;
let CachedList: LlmCache | null = null;

// Get cached LLM list
export function getCachedLlmList(): Record<string, any> | null {
  if (!CachedList) return null;
  const age = Date.now() - CachedList.timestamp;
  if (
    !CachedList.identity ||
    CachedList.identity !== getAuthorization() ||
    age < 0 ||
    age > CacheDuration
  ) {
    clearLlmCache();
    return null;
  }
  return CachedList.data;
}

// Set LLM list to cache
export function setCachedLlmList(
  data: Record<string, any>,
  identity: string,
): void {
  CachedList =
    identity && identity === getAuthorization()
      ? { data, timestamp: Date.now(), identity }
      : null;
}

// Clear LLM list cache
export function clearLlmCache(): void {
  CachedList = null;
  try {
    localStorage.removeItem('ragflow_llm_list_cache');
  } catch {
    /* Model lookup also works when browser storage is unavailable. */
  }
}

clearLlmCache();
