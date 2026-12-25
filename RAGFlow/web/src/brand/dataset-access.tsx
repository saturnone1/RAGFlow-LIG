import { useFetchKnowledgeBaseConfiguration } from '@/hooks/use-knowledge-request';
import { useFetchUserInfo } from '@/hooks/use-user-setting-request';
import { IDataset } from '@/interfaces/database/dataset';
import { useTranslation } from 'react-i18next';

export function DatasetAccessBadge({
  dataset,
  compact = false,
}: {
  dataset: IDataset;
  compact?: boolean;
}) {
  const { data: user } = useFetchUserInfo();
  const { i18n } = useTranslation();
  const korean = i18n.language.startsWith('ko');
  const owner = dataset.tenant_id === user?.id;
  const ownerName =
    dataset.nickname ||
    (owner ? user?.nickname || user?.email : undefined) ||
    dataset.tenant_id;
  const scope =
    dataset.permission === 'team'
      ? korean
        ? '팀 공유'
        : 'Team shared'
      : korean
        ? '개인 전용'
        : 'Private';
  if (compact)
    return (
      <span
        className="ml-2 shrink-0 rounded border border-border-button px-1.5 py-0.5 text-xs"
        title={`${scope} · ${ownerName} · ${owner ? (korean ? '내 소유' : 'Owned by me') : korean ? '가입 팀' : 'Team membership'}`}
      >
        {scope}
      </span>
    );
  return (
    <span className="flex min-w-0 flex-wrap gap-2 text-xs" title={ownerName}>
      <span>
        {dataset.permission === 'team'
          ? korean
            ? '팀 공유'
            : 'Team shared'
          : korean
            ? '개인 전용'
            : 'Private'}
      </span>
      <span className="max-w-40 truncate">{ownerName}</span>
      <span>
        {owner
          ? korean
            ? '내 소유'
            : 'Owned by me'
          : korean
            ? '가입 팀을 통한 접근'
            : 'Through team membership'}
      </span>
    </span>
  );
}

export function DatasetAccessPanel() {
  const { data: dataset } = useFetchKnowledgeBaseConfiguration();
  const { i18n } = useTranslation();
  const korean = i18n.language.startsWith('ko');
  if (!dataset?.id) return null;
  return (
    <section className="mb-4 rounded-lg border border-border-button p-4 text-sm break-words">
      <DatasetAccessBadge dataset={dataset} />
      <p className="mt-2">
        {dataset.permission === 'team'
          ? korean
            ? '소유자의 팀에 가입한 사용자에게 공유됩니다. 다른 팀에는 자동 공유되지 않습니다.'
            : "Shared with the owner's team, not automatically with other teams."
          : korean
            ? '소유자만 접근할 수 있으며 팀 멤버에게도 공개되지 않습니다.'
            : 'Only the owner can access this dataset, not other team members.'}
      </p>
      <p className="mt-2 text-text-secondary">
        {korean
          ? '설정과 삭제는 소유자가 관리합니다. 팀에서 가입 계정을 추가·제거할 수 있으며, 개인 API 키를 사용하는 MCP에도 동일한 접근 범위가 적용됩니다.'
          : 'The owner manages settings and deletion. Add or remove registered accounts in Team. MCP applies the same access scope through each personal API key.'}
      </p>
    </section>
  );
}

export function TeamAccessGuide() {
  const { i18n } = useTranslation();
  const korean = i18n.language.startsWith('ko');
  return (
    <section className="m-4 rounded-lg border border-border-button p-4 text-sm leading-6 break-words">
      <p className="font-semibold">
        {korean ? '사내 팀·권한 관리' : 'Internal team access'}
      </p>
      <p>
        {korean
          ? '이미 가입한 계정의 이메일로 멤버를 즉시 추가합니다. 메일 발송이나 초대 수락은 필요하지 않습니다.'
          : 'Add an existing registered account by email. No email delivery or invitation acceptance is required.'}
      </p>
      <p>
        {korean
          ? '팀 공유 데이터셋만 멤버에게 보입니다. 개인 전용 데이터셋은 공유하지 않습니다. MCP에는 각자 자신의 API 키를 사용하십시오.'
          : 'Members see team-shared datasets, not private ones. Each MCP user must use their own API key.'}
      </p>
    </section>
  );
}
