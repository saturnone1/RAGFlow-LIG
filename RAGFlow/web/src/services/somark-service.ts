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

import api from '@/utils/api';
import request from '@/utils/next-request';

/**
 * The callers show their own errors. A request that fails on the way counts as
 * a failure of the server (500), without the shared notification.
 */
const quietConfig = {
  skipGlobalErrorNotification: true,
};

export const startSoMarkSignIn = (payload: {
  site: string;
  page_origin: string;
  provider_name?: string;
  instance_name?: string;
}) => request.post(api.somarkSignInStart(), payload, quietConfig as any);

export const pollSoMarkSignIn = (payload: { flow_id: string }) =>
  request.post(api.somarkSignInResult(), payload, quietConfig as any);

export const fetchSoMarkAuthStatus = (payload: {
  provider_name: string;
  instance_name: string;
}) => request.post(api.somarkAuthStatus(), payload);

export const fetchSoMarkUsage = (providerName: string, instanceName: string) =>
  request.get(api.somarkUsage(providerName, instanceName), quietConfig as any);
