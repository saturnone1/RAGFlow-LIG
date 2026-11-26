import { useFetchKnowledgeBaseConfiguration } from '@/hooks/use-knowledge-request';
import { useFetchUserInfo, useListTenantUser } from '@/hooks/use-user-setting-request';
import { IDataset } from '@/interfaces/database/dataset';
import { useTranslation } from 'react-i18next';

export function DatasetAccessBadge({ dataset }: { dataset: IDataset }) {
  const { data: user } = useFetchUserInfo();
  const { i18n } = useTranslation();
  const ko = i18n.resolvedLanguage?.startsWith('ko');
  const owner = dataset.tenant_id === user?.id;
  const shared = dataset.permission === 'team';
  const ownerName = dataset.nickname || (owner ? user?.nickname || user?.email : undefined) || dataset.tenant_id;
  return (
    <span className="flex flex-wrap gap-2 text-xs" title={ko ? `소유자: ${ownerName}` : `Owner: ${ownerName}`}>
      <span>{shared ? (ko ? '팀 공유' : 'Team shared') : (ko ? '개인 전용' : 'Private')}</span>
      <span>{ownerName}</span>
      <span>{owner ? (ko ? '내 소유' : 'Owned by me') : (ko ? '가입 팀을 통해 접근' : 'Access through membership')}</span>
    </span>
  );
}

export function DatasetAccessPanel() {
  const { data: dataset } = useFetchKnowledgeBaseConfiguration();
  const { data: user } = useFetchUserInfo();
  const { data: members } = useListTenantUser();
  const { i18n } = useTranslation();
  const ko = i18n.resolvedLanguage?.startsWith('ko');
  if (!dataset?.id) return null;
  const owner = dataset.tenant_id === user?.id;
  const shared = dataset.permission === 'team';
  const names = owner && shared ? (members ?? []).filter((member) => member.role === 'normal').map((member) => member.nickname || member.email) : [];
  return (
    <div className="mb-4 rounded-lg border border-border-default p-4 text-sm" aria-label={ko ? '데이터셋 접근 범위' : 'Dataset access scope'}>
      <DatasetAccessBadge dataset={dataset} />
      <p className="mt-2">{shared
        ? (ko ? '이 데이터셋 소유자의 팀에 가입한 사용자에게 공유됩니다. 다른 팀에는 자동 공유되지 않습니다.' : "Shared with members of this dataset owner's team. Other teams are not automatically included.")
        : (ko ? '소유자만 접근할 수 있습니다. 팀 멤버에게도 공개되지 않습니다.' : 'Only the owner can access this dataset, including when they belong to a team.')}</p>
      {names.length > 0 && <p className="mt-2">{ko ? '공유 멤버: ' : 'Shared with: '}{names.join(', ')}</p>}
      <p className="mt-2 text-text-secondary">{owner
        ? (ko ? '설정과 삭제는 소유자가 관리합니다. 공유 멤버는 개인 설정 → 팀에서 추가·제거합니다.' : 'The owner manages settings and deletion. Add or remove members in Personal settings → Team.')
        : (ko ? '설정 변경과 데이터셋 삭제는 소유자에게 요청하세요. 자신의 개인 API 키로 MCP에서도 동일한 범위에 접근합니다.' : 'Ask the owner to change settings or delete the dataset. Your personal API key gives MCP the same access scope.')}</p>
    </div>
  );
}

export function TeamAccessGuide() {
  const { i18n } = useTranslation();
  const ko = i18n.resolvedLanguage?.startsWith('ko');
  return (
    <div className="m-4 rounded-lg border border-border-default p-4 text-sm leading-6">
      <p>{ko ? '각 계정에는 자신의 팀 공간이 있습니다. 아래 멤버 목록은 내 팀에 접근할 수 있는 사람들입니다.' : 'Each account owns a team workspace. The members below can access your team-shared datasets.'}</p>
      <p>{ko ? '가입한 팀은 다른 소유자가 나에게 공유한 공간입니다. 그 팀의 개인 전용 데이터셋은 보이지 않습니다.' : 'Joined teams are workspaces shared with you by other owners. Their private datasets remain hidden.'}</p>
      <p>{ko ? '멤버 추가만으로 모든 데이터셋이 공개되지는 않습니다. 데이터셋 설정의 공개 범위를 팀 공유로 바꿔야 합니다.' : 'Adding a member does not expose every dataset. Set the dataset permission to Team to share it.'}</p>
    </div>
  );
}
