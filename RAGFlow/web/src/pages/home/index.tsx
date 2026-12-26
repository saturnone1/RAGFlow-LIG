import { PageFrame } from '@/components/page-frame';
import { Recents } from './recents';
import { Templates } from './templates';

const Home = () => {
  return (
    <div className="h-full pt-2.5">
      <PageFrame className="overflow-y-auto rounded-xl border border-border-default px-6 py-5">
        <article className="w-full space-y-7 pb-8">
          <Recents />
          <Templates />
        </article>
      </PageFrame>
    </div>
  );
};

export default Home;
