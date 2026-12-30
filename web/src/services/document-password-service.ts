import request, { type SessionRequestConfig } from '@/utils/next-request';

const endpoint = (documentId: string) =>
  `/v1/document_password/${encodeURIComponent(documentId)}`;

export async function getDocumentPasswordStatus(
  documentId: string,
  signal: AbortSignal,
  authorization: string,
): Promise<boolean> {
  const config: SessionRequestConfig = {
    signal,
    headers: { Authorization: authorization },
    skipToken: true,
    sessionIdentity: authorization,
  };
  const { data } = await request.get(endpoint(documentId), config);
  if (data.code !== 0 || typeof data.data?.configured !== 'boolean') {
    throw new Error('Document password status is unavailable');
  }
  return data.data.configured;
}

export async function saveDocumentPassword(
  documentId: string,
  value: { password: string } | { clear: true },
  signal: AbortSignal,
  authorization: string,
): Promise<boolean> {
  const config: SessionRequestConfig = {
    signal,
    headers: { Authorization: authorization },
    skipToken: true,
    sessionIdentity: authorization,
  };
  const { data } = await request.put(endpoint(documentId), value, config);
  if (data.code !== 0 || typeof data.data?.configured !== 'boolean') {
    throw new Error('Document password could not be saved');
  }
  return data.data.configured;
}
