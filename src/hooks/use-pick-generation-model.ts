import { useCallback, useMemo } from 'react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { createChatBrowserClient, type ChatBrowserClient } from '@/lib/chat/browser-client';
import { pickExplicitModel, type ExplicitModelDomain, type ExplicitModelWrite } from '@/lib/chat/explicit-model';
import { schemaText } from '@/lib/product-schema';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

/** Stores a pick on the server, then on the session this page holds, so opening the session again shows it (#1452). */
export function explicitModelWrite(
  client: Pick<ChatBrowserClient, 'setExplicitModel3D' | 'setExplicitModelImage'>, domain: ExplicitModelDomain,
): ExplicitModelWrite {
  return async (sessionId, model) => {
    await (domain === 'image' ? client.setExplicitModelImage(sessionId, model) : client.setExplicitModel3D(sessionId, model));
    useChatStore.getState().updateSessionModel(sessionId, domain, model || null);
  };
}

/**
 * #103/#239: a 2D or 3D pick is the person's explicit lock for this session; null clears it (#546). Every place where
 * the person switches the model goes through here (#1440), so the model shown is the one the conversation uses and
 * bills. Restoring a session and replacing a retired model call setModel directly and mark nothing. A pick before the
 * session exists waits for the first send; later picks are serialized per session and the newest wins.
 */
export function usePickGenerationModel(): (domain: ExplicitModelDomain, model: string | null) => void {
  const { schema } = useProductSchema();
  const client = useMemo(() => createChatBrowserClient(schema), [schema]);
  return useCallback((domain, model) => {
    const { modelByDomain, setModel } = useWorkspaceStore.getState();
    const sessionId = useChatStore.getState().activeSessionId;
    const previous = modelByDomain[domain];
    setModel(domain, model);
    const { routes } = schema.runtime.http;
    if (!(domain === 'image' ? routes.chat_session_model2d : routes.chat_session_model3d)) return;
    pickExplicitModel(domain, {
      sessionId,
      model: model ?? '',
      previous,
      write: explicitModelWrite(client, domain),
      onFailure: (accepted) => {
        // #1452: another session is open by now and shows its own model.
        if (sessionId === null || useChatStore.getState().activeSessionId === sessionId) setModel(domain, accepted || null);
        toast.error(schemaText(schema, 'ui.studio.picker.lock_failed'));
      },
    });
  }, [client, schema]);
}
