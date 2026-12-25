import { Button } from '@/components/ui/button';
import {
  useClientOcrDevices,
  useRemoveClientOcrDevice,
} from '@/hooks/use-client-ocr';
import clientOcrService from '@/services/client-ocr-service';
import { getAuthorization } from '@/utils/authorization-util';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useFormContext, useWatch } from 'react-hook-form';

export function ClientOcrStatus({ name }: { name: string }) {
  const { control } = useFormContext();
  const selection = useWatch({ control, name });
  const engine =
    selection?.toLowerCase() === 'client-deepdoc'
      ? 'deepdoc'
      : selection?.toLowerCase() === 'client-paddleocr-vl'
        ? 'paddleocr-vl'
        : '';
  const identity = getAuthorization();
  if (!engine) return null;
  return (
    <PersonalDeviceStatus
      key={`${engine}:${identity}`}
      engine={engine}
      identity={identity}
    />
  );
}

function PersonalDeviceStatus({
  engine,
  identity,
}: {
  engine: string;
  identity: string;
}) {
  const devices = useClientOcrDevices(true);
  const removal = useRemoveClientOcrDevice();
  const { i18n } = useTranslation();
  const korean = i18n.language.startsWith('ko');
  const [status, setStatus] = useState({ device: '', message: '' });
  const [removalFailed, setRemovalFailed] = useState(false);
  const generation = useRef(0);
  const active = useRef<AbortController | null>(null);
  useEffect(
    () => () => {
      generation.current++;
      active.current?.abort();
    },
    [],
  );
  const registered = devices.data?.find((device) => device.engine === engine);
  const handleRefresh = () => {
    generation.current++;
    active.current?.abort();
    setStatus({ device: '', message: '' });
    setRemovalFailed(false);
    void devices.refetch();
  };
  const handleCheck = async () => {
    const request = ++generation.current;
    active.current?.abort();
    const controller = new AbortController();
    active.current = controller;
    setStatus({
      device: registered?.id ?? '',
      message: korean ? '장치 연결 확인 중…' : 'Checking device…',
    });
    try {
      const { data } = await clientOcrService.check(
        {
          engine,
          signal: controller.signal,
          headers: { Authorization: identity },
          skipToken: true,
          sessionIdentity: identity,
        },
        true,
      );
      if (generation.current !== request || controller.signal.aborted) return;
      setStatus({
        device: registered?.id ?? '',
        message:
          data.code === 0
            ? korean
              ? '본인 OCR 장치가 준비되어 있습니다.'
              : 'Your OCR device is ready.'
            : korean
              ? '장치 연결을 확인하십시오.'
              : 'Check your device connection.',
      });
    } catch {
      if (generation.current === request && !controller.signal.aborted)
        setStatus({
          device: registered?.id ?? '',
          message: korean
            ? '장치 연결을 확인하십시오.'
            : 'Check your device connection.',
        });
    }
  };
  const handleRemove = async () => {
    if (removal.isPending) return;
    const request = ++generation.current;
    active.current?.abort();
    setStatus({ device: '', message: '' });
    setRemovalFailed(false);
    try {
      await removal.mutateAsync(engine);
    } catch {
      if (generation.current === request && getAuthorization() === identity)
        setRemovalFailed(true);
    }
  };
  return (
    <section
      className="mt-3 rounded border border-border-button p-3 text-sm break-words"
      role="status"
    >
      <p className="font-semibold">
        {korean ? '본인 PC 전용 OCR' : 'Personal PC OCR'}
      </p>
      <p>
        {registered &&
        registered.online !== false &&
        registered.ready !== false &&
        status.device === registered.id &&
        !devices.isError &&
        !devices.isFetching
          ? status.message
          : devices.isPending
            ? korean
              ? '장치 확인 중…'
              : 'Loading devices…'
            : devices.isError
              ? korean
                ? '장치 조회 실패'
                : 'Could not load devices'
              : registered
                ? registered.online === false
                  ? korean
                    ? '본인 PC의 연결이 끊겼습니다. 개인 OCR Compose를 실행하면 대기 작업을 가져옵니다.'
                    : 'Your PC is offline. Start its personal OCR Compose stack to fetch queued jobs.'
                  : registered.ready === false
                    ? korean
                      ? 'PC는 연결되어 있지만 OCR 엔진이 준비되지 않았습니다. 클라이언트 컨테이너의 모델 상태를 확인하세요.'
                      : 'Your PC is connected, but its OCR engine is not ready. Check the client container model status.'
                    : korean
                      ? '문서 업로더 본인의 PC가 서버에서 작업을 가져옵니다. 해당 PC의 Docker를 켜 두세요.'
                      : "The uploader's own PC fetches work from the server. Keep Docker running on that PC."
                : korean
                  ? '등록 장치가 없습니다. 개인 OCR Compose에 서버 주소와 본인 RAGFlow API 키만 설정해 실행하세요. HTTP 또는 인증서 검증 없는 HTTPS로 연결하며 CA 파일은 필요 없습니다.'
                  : 'No registered device. Start personal OCR Compose with the server address and your own RAGFlow API key. HTTP and unverified HTTPS need no CA files.'}
      </p>
      <div className="mt-2 flex flex-wrap gap-2">
        {registered && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={handleCheck}
          >
            {korean ? '연결 확인' : 'Check connection'}
          </Button>
        )}
        <Button type="button" variant="ghost" size="sm" onClick={handleRefresh}>
          {korean ? '장치 새로고침' : 'Refresh devices'}
        </Button>
        {registered && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={handleRemove}
            disabled={removal.isPending}
          >
            {korean ? '장치 등록 해제' : 'Remove registration'}
          </Button>
        )}
      </div>
      {removalFailed && (
        <p role="alert" className="mt-2 text-state-error">
          {korean
            ? '장치 등록 해제에 실패했습니다. 다시 시도하세요.'
            : 'Could not remove the device registration. Retry.'}
        </p>
      )}
      <p className="mt-1 text-text-secondary">
        {korean
          ? 'PC 인바운드 포트·장치 인증서·별도 장치 키는 필요 없습니다. 팀 문서도 최초 업로더의 PC만 사용합니다. 등록 해제·교체 후 기존 실행기는 자동으로 등록을 되찾지 않습니다. 다시 연결하려면 본인 PC의 OCR 실행기를 재시작하세요.'
          : 'No PC inbound port, device certificate or separate device key is needed. Team documents use only their original uploader’s PC. A removed or replaced client does not take registration back automatically. Restart your PC OCR runner to connect again.'}
      </p>
    </section>
  );
}
