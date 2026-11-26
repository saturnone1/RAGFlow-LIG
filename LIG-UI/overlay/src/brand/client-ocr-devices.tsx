import { useEffect, useRef, useState } from 'react';
import { useWatch, useFormContext } from 'react-hook-form';
import { getAuthorization } from '@/utils/authorization-util';

type Device = { id: string; engine: string };

export function ClientOcrDevices({ selectionName }: { selectionName: string }) {
  const { control } = useFormContext();
  const selected: string = useWatch({ control, name: selectionName });
  const [devices, setDevices] = useState<Device[]>([]);
  const [status, setStatus] = useState('');
  const [revision, setRevision] = useState(0);
  const authorization = getAuthorization();
  const viewKey = `${selected}\0${authorization}`;
  const currentView = useRef(viewKey);
  currentView.current = viewKey;
  const isClient = selected === 'Client-PaddleOCR-VL' || selected === 'Client-DeepDOC';
  useEffect(() => {
    if (!isClient) return;
    const controller = new AbortController();
    setDevices([]);
    setStatus('본인 계정의 OCR 장치 확인 중…');
    fetch('/v1/client_ocr/devices', {
      headers: { Authorization: authorization }, signal: controller.signal, cache: 'no-store',
    }).then(async (response) => {
      if (!response.ok) throw new Error('조회 실패');
      const body = await response.json();
      if (body.code !== 0 || !Array.isArray(body.data)) throw new Error('조회 실패');
      if (currentView.current !== viewKey) return;
      setDevices(body.data);
      setStatus('');
    }).catch((error: Error) => { if (error.name !== 'AbortError' && currentView.current === viewKey) setStatus('장치 조회 실패. 로그인 상태와 서버 연결을 확인하십시오.'); });
    return () => controller.abort();
  }, [isClient, selected, authorization, viewKey, revision]);
  if (!isClient) return null;
  const engine = selected === 'Client-DeepDOC' ? 'deepdoc' : 'paddleocr-vl';
  const registered = devices.some((device) => device.engine === engine);
  const check = async () => {
    setStatus('장치 연결 확인 중…');
    try {
      const response = await fetch(`/v1/client_ocr/devices/${engine}/check`, { method: 'POST', headers: { Authorization: getAuthorization() } });
      const body = await response.json();
      if (currentView.current !== viewKey) return;
      setStatus(response.ok && body.code === 0 ? '본인 OCR 장치가 준비되어 있습니다.' : '장치 연결 실패. Docker·IP·인증서·방화벽을 확인하십시오.');
    } catch { if (currentView.current === viewKey) setStatus('장치 연결 확인 실패'); }
  };
  return <div className="mt-3 rounded border border-primary/30 p-3 text-sm" role="status">
    <p className="font-medium">본인 PC 전용 OCR</p>
    <p>{status || (registered ? '본인 계정의 장치가 등록되어 있습니다. PC의 Docker를 실행해 두십시오.' : '등록 장치가 없습니다. 개인 OCR 묶음의 README 안내에 따라 인증서를 준비하고 docker compose run --rm --no-deps register를 실행하십시오.')}</p>
    {registered && <button type="button" className="mt-2 underline" onClick={check}>연결 확인</button>}
    <button type="button" className="ml-3 mt-2 underline" onClick={() => setRevision((value) => value + 1)}>장치 새로고침</button>
    <p className="mt-1 text-text-secondary">문서 업로더 본인의 장치만 사용합니다. 팀원 문서는 해당 팀원이 장치를 등록해야 합니다. PC가 꺼져 있으면 대기하며 다른 PC로 우회하지 않습니다.</p>
  </div>;
}
