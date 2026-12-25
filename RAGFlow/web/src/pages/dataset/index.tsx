import { useFetchKnowledgeBaseConfiguration } from '@/hooks/use-knowledge-request';
import { OwnerTenantIdContext } from '@/pages/agent/context';
import { KnowledgeBaseProvider } from '@/pages/dataset/contexts/knowledge-base-context';

import { Link, Outlet } from 'react-router';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { SideBar } from './sidebar';

export default function DatasetWrapper() {
  const { data, loading, isError, refetch } =
    useFetchKnowledgeBaseConfiguration();
  const { t } = useTranslation();

  if (!data?.id) {
    return isError || !loading ? (
      <section role="alert" className="p-6 space-y-4">
        <h1>{t('setting.datasetUnavailable')}</h1>
        <p>{t('setting.datasetUnavailableDescription')}</p>
        <Button onClick={() => void refetch()}>{t('setting.retryLoad')}</Button>
        <Link to="/datasets">{t('common.back')}</Link>
      </section>
    ) : (
      <p role="status" className="p-6">
        {t('setting.datasetLoading')}
      </p>
    );
  }

  return (
    <OwnerTenantIdContext.Provider value={data?.tenant_id ?? ''}>
      <KnowledgeBaseProvider knowledgeBase={data} loading={loading}>
        <article className="pt-3 size-full min-w-0 grid grid-cols-1 grid-rows-[auto_minmax(0,1fr)] md:grid-cols-[auto_minmax(0,1fr)] md:grid-rows-1">
          <SideBar dataset={data} />

          <Outlet />
        </article>
      </KnowledgeBaseProvider>
    </OwnerTenantIdContext.Provider>
  );
}
