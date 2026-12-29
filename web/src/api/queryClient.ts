import { MutationCache, QueryClient } from '@tanstack/react-query';
import { notify } from '../ui/toast';
import { ApiRequestError } from './client';

declare module '@tanstack/react-query' {
  interface Register {
    /** `shown`: the caller shows the error itself, for example in a dialog. */
    mutationMeta: { shown?: boolean };
  }
}

export function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 10_000, // live events make queries stale sooner
        retry: (failures, error) => failures < 2 && !(error instanceof ApiRequestError && error.status >= 400 && error.status < 500),
      },
    },
    mutationCache: new MutationCache({
      onError: (error, _variables, _context, mutation) => {
        if (!mutation.meta?.shown) notify('bad', 'That did not work', error.message);
      },
    }),
  });
}
