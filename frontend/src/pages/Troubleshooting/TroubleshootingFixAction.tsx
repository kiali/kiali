import type * as React from 'react';
import { InteractAI } from 'components/Ai/InteractAI';
import { homeCluster, isMultiCluster } from 'config/ServerConfig';
import { useAIInteraction } from 'hooks/aiInteraction';
import type { TroubleshootingProblem } from 'types/Chatbot';
import { t } from 'utils/I18nUtils';

type Props = {
  dataTest: string;
  problem: TroubleshootingProblem;
};

export const TroubleshootingFixAction: React.FC<Props> = ({ dataTest, problem }) => {
  const { canSendPrompt, chatAllowed, chatEnabled } = useAIInteraction();
  const action = problem.suggestedActions?.find(a => a.type === 'Analyze' || a.type === 'Question');
  const suggestion = action?.prompt || problem.suggestedPrompt || '';
  const summary = problem.title || problem.problem;
  const cluster = problem.cluster || homeCluster?.name;
  const clusterSuffix = isMultiCluster && cluster ? ` in cluster '${cluster}'` : '';
  const target = `${problem.target}${clusterSuffix}`;
  const context = `Context: User is troubleshooting ${target}. Issue: ${problem.problem}. Impact: ${problem.impact}.`;
  const prompt = action || suggestion ? `${context}\n\n${suggestion}` : '';

  return (
    <InteractAI
      dataTest={dataTest}
      description={target}
      disabled={!canSendPrompt(prompt)}
      mode="troubleshoot"
      problem={`[${problem.id}] ${summary}`}
      prompt={prompt}
      tooltip={chatAllowed ? t('Fix it with AI') : t('Chatbot is not allowed for this user')}
      visible={chatEnabled}
    />
  );
};
