import {
  getDocumentPasswordStatus,
  saveDocumentPassword,
} from '@/services/document-password-service';
import { getAuthorization } from '@/utils/authorization-util';
import { useEffect, useMemo, useRef, useState } from 'react';

// Password values stay out of query/mutation caches and persistent browser storage.
export function useDocumentPassword(documentId: string) {
  const identity = getAuthorization();
  const context = useMemo(
    () => ({ active: false, documentId, identity }),
    [documentId, identity],
  );
  const statusRequest = useRef<AbortController | null>(null);
  const saveRequest = useRef<AbortController | null>(null);
  const [configured, setConfigured] = useState(false);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    context.active = true;
    const controller = new AbortController();
    statusRequest.current = controller;
    const current = () =>
      context.active &&
      !controller.signal.aborted &&
      getAuthorization() === identity;
    setLoading(true);
    setSaving(false);
    setFailed(false);
    setConfigured(false);
    if (!identity) {
      setLoading(false);
      return () => {
        context.active = false;
        controller.abort();
      };
    }
    getDocumentPasswordStatus(documentId, controller.signal, identity)
      .then((value) => {
        if (current()) setConfigured(value);
      })
      .catch(() => {
        if (current()) setFailed(true);
      })
      .finally(() => {
        if (current()) setLoading(false);
      });
    return () => {
      context.active = false;
      controller.abort();
      saveRequest.current?.abort();
    };
  }, [documentId, identity, context]);

  const save = async (value: { password: string } | { clear: true }) => {
    if (!context.active || !identity || getAuthorization() !== identity)
      return false;
    statusRequest.current?.abort();
    saveRequest.current?.abort();
    const controller = new AbortController();
    saveRequest.current = controller;
    const current = () =>
      context.active &&
      !controller.signal.aborted &&
      saveRequest.current === controller &&
      getAuthorization() === identity;
    setLoading(false);
    setSaving(true);
    setFailed(false);
    try {
      const configured = await saveDocumentPassword(
        documentId,
        value,
        controller.signal,
        identity,
      );
      if (!current()) return false;
      setConfigured(configured);
      return true;
    } catch {
      if (current()) setFailed(true);
      return false;
    } finally {
      if (current()) setSaving(false);
    }
  };

  return { configured, loading, saving, failed, save };
}
