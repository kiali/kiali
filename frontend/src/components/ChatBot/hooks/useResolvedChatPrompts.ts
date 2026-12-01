import React from 'react';
import { useLocation } from 'react-router';
import { useSelector } from 'react-redux';
import type { Prompt as ChatPrompt } from 'types/Chatbot';
import { activeNamespacesSelector } from 'store/Selectors';
import { namespacesToString } from 'types/Namespace';
import * as API from 'services/Api';
import { DataPrompts } from '../DataPrompts';
import { derivePromptCategory } from '../promptCategory';
import { useLocationContext } from './useLocationContext';
import { useChatResourceHealth } from './useChatResourceHealth';
import { buildPromptContext, buildPromptVariables, enrichPromptContext, substitutePrompts } from '../promptContext';

/** Page-context chat prompts (API first, DataPrompts fallback), with variables substituted. */
export const useResolvedChatPrompts = (): ChatPrompt[] => {
  const location = useLocation();
  const category = derivePromptCategory(location.pathname);
  const [promptData, setPromptData] = React.useState<ChatPrompt[]>([]);
  const activeNamespaces = useSelector(activeNamespacesSelector);
  const [kind, name, namespace, istio, clusterName] = useLocationContext();

  React.useEffect(() => {
    let cancelled = false;
    API.getChatPrompts(category)
      .then(response => {
        if (!cancelled) {
          setPromptData(response.data.length > 0 ? response.data : DataPrompts[category] || []);
        }
      })
      .catch(() => {
        if (!cancelled) {
          setPromptData(DataPrompts[category] || []);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [category]);

  const promptContext = React.useMemo(
    () =>
      enrichPromptContext(
        buildPromptContext(kind, name, namespace, istio, clusterName),
        activeNamespaces.length > 0 ? namespacesToString(activeNamespaces) : ''
      ),
    [activeNamespaces, kind, name, namespace, istio, clusterName]
  );
  const resourceHealthStatus = useChatResourceHealth(promptContext);
  const promptVariables = React.useMemo(
    () => buildPromptVariables(promptContext, resourceHealthStatus),
    [promptContext, resourceHealthStatus]
  );

  return React.useMemo(() => substitutePrompts(promptData, promptVariables), [promptData, promptVariables]);
};
