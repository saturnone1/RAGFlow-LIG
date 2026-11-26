import clientOcrService from '@/services/client-ocr-service';
import type { ClientOcrDevice } from '@/interfaces/database/client-ocr';
import { getAuthorization } from '@/utils/authorization-util';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

const ClientOcrKeys = {
  policy: () => ['clientOcr', 'policy'] as const,
  devices: (identity: string) => ['clientOcr', 'devices', identity] as const,
};

export function useClientOcrPolicy() {
  return useQuery({
    queryKey: ClientOcrKeys.policy(),
    queryFn: async () => {
      const { data } = await clientOcrService.policy();
      if (data.code !== 0) throw new Error('OCR policy unavailable');
      return data.data as { client_only: boolean; default_parser: string };
    },
    staleTime: 0,
  });
}

export function useClientOcrDevices(enabled: boolean) {
  const identity = getAuthorization();
  return useQuery({
    queryKey: ClientOcrKeys.devices(identity),
    enabled: enabled && !!identity,
    gcTime: 0,
    staleTime: 0,
    refetchInterval: 15_000,
    refetchIntervalInBackground: false,
    queryFn: async ({ signal }) => {
      const { data } = await clientOcrService.devices(
        {
          signal,
          headers: { Authorization: identity },
          skipToken: true,
          sessionIdentity: identity,
        },
        true,
      );
      if (data.code !== 0 || !Array.isArray(data.data))
        throw new Error('OCR registry unavailable');
      return data.data as ClientOcrDevice[];
    },
  });
}

export function useRemoveClientOcrDevice() {
  const identity = getAuthorization();
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (engine: string) => {
      const { data } = await clientOcrService.remove(
        {
          engine,
          headers: { Authorization: identity },
          skipToken: true,
          sessionIdentity: identity,
        },
        true,
      );
      if (data.code !== 0) throw new Error('Could not remove OCR registration');
    },
    onSuccess: () =>
      client.invalidateQueries({ queryKey: ClientOcrKeys.devices(identity) }),
  });
}
