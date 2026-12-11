import * as React from 'react';
import { SettingsForm } from '@patternfly/chatbot';
import {
  Button,
  ButtonVariant,
  Divider,
  Dropdown,
  MenuToggle,
  Select,
  SelectGroup,
  SelectList,
  SelectOption,
  Switch,
  Tooltip,
  type MenuToggleElement
} from '@patternfly/react-core';
import { ChatAIActions } from 'actions/ChatAIActions';
import { useKialiDispatch, useKialiSelector } from 'hooks/redux';
import { kialiStyle } from 'styles/StyleUtils';
import { persistAlwaysNavigatePreference, persistReviewPromptBeforeSendPreference } from 'utils/ChatAIPreferences';
import { t } from 'utils/I18nUtils';

type ChatBotSettingsProps = {
  onSelectProviderModel: (
    _event: React.MouseEvent<Element, MouseEvent> | undefined,
    value: string | number | undefined
  ) => void;
};

const settingsMenuStyle = kialiStyle({
  maxWidth: '24rem',
  minWidth: '20rem',
  overflow: 'visible',
  padding: 'var(--pf-t--global--spacer--sm)'
});

// PatternFly SettingsForm defaults to overflow: scroll (always shows bars).
const settingsFormStyle = kialiStyle({
  overflow: 'visible',
  $nest: {
    '& .pf-chatbot__settings-form-row': {
      gap: 'var(--pf-t--global--spacer--md)'
    },
    '& .pf-chatbot__settings-label': {
      flex: '1 1 auto',
      paddingRight: 'var(--pf-t--global--spacer--sm)'
    }
  }
});

const modelSelectStyle = kialiStyle({
  maxWidth: '12rem',
  minWidth: '8rem'
});

export const ChatBotSettings: React.FC<ChatBotSettingsProps> = ({ onSelectProviderModel }) => {
  const dispatch = useKialiDispatch();
  const alwaysNavigate = useKialiSelector(state => state.ai.chat.alwaysNavigate);
  const reviewPromptBeforeSend = useKialiSelector(state => state.ai.chat.reviewPromptBeforeSend);
  const selectedProvider = useKialiSelector(state => state.ai.chat.selectedProvider);
  const selectedModel = useKialiSelector(state => state.ai.chat.selectedModel);
  const providers = useKialiSelector(state => state.ai.chat.providers);
  const [isOpen, setIsOpen] = React.useState(false);
  const [isModelMenuOpen, setIsModelMenuOpen] = React.useState(false);

  const handleAlwaysNavigateChange = (_event: React.FormEvent<HTMLInputElement>, checked: boolean): void => {
    persistAlwaysNavigatePreference(checked);
    dispatch(ChatAIActions.setAlwaysNavigate({ alwaysNavigate: checked }));
  };

  const handleReviewPromptBeforeSendChange = (_event: React.FormEvent<HTMLInputElement>, checked: boolean): void => {
    persistReviewPromptBeforeSendPreference(checked);
    dispatch(ChatAIActions.setReviewPromptBeforeSend({ reviewPromptBeforeSend: checked }));
  };

  const modelSelector =
    selectedProvider && selectedModel ? (
      <Select
        isOpen={isModelMenuOpen}
        selected={`${selectedProvider}:${selectedModel}`}
        shouldFocusToggleOnSelect
        onOpenChange={setIsModelMenuOpen}
        onSelect={(event, value) => {
          onSelectProviderModel(event, value);
          setIsModelMenuOpen(false);
        }}
        toggle={(toggleRef: React.Ref<MenuToggleElement>) => (
          <MenuToggle
            ref={toggleRef}
            aria-label={t('Select model')}
            className={modelSelectStyle}
            data-test="chatbot-model-selector"
            isExpanded={isModelMenuOpen}
            onClick={() => setIsModelMenuOpen(open => !open)}
          >
            {selectedModel}
          </MenuToggle>
        )}
      >
        {providers.map((provider, index) => (
          <React.Fragment key={provider.name}>
            <SelectGroup label={provider.name} labelHeadingLevel="h3">
              <SelectList>
                {provider.models.map(model => (
                  <SelectOption
                    key={`${provider.name}:${model.name}`}
                    value={`${provider.name}:${model.name}`}
                    isSelected={provider.name === selectedProvider && model.name === selectedModel}
                  >
                    {model.name}
                  </SelectOption>
                ))}
              </SelectList>
            </SelectGroup>
            {index < providers.length - 1 && <Divider />}
          </React.Fragment>
        ))}
      </Select>
    ) : null;

  return (
    <Dropdown
      className="pf-chatbot__options"
      isOpen={isOpen}
      onOpenChange={open => {
        setIsOpen(open);
        if (!open) {
          setIsModelMenuOpen(false);
        }
      }}
      popperProps={{ appendTo: 'inline', position: 'right', preventOverflow: true }}
      toggle={(toggleRef: React.Ref<MenuToggleElement>) => (
        <Tooltip content={t('AI settings')} position="bottom">
          <Button
            ref={toggleRef as React.Ref<HTMLButtonElement>}
            aria-expanded={isOpen}
            aria-label={t('AI settings')}
            data-test="chatbot-ai-settings"
            isSettings
            onClick={() => setIsOpen(open => !open)}
            size="sm"
            variant={ButtonVariant.plain}
          />
        </Tooltip>
      )}
    >
      <div
        className={settingsMenuStyle}
        data-test="chatbot-ai-settings-menu"
        onClick={event => event.stopPropagation()}
        onKeyDown={event => event.stopPropagation()}
        role="presentation"
      >
        <SettingsForm
          className={settingsFormStyle}
          isCompact
          fields={[
            ...(modelSelector
              ? [
                  {
                    field: modelSelector,
                    id: 'chatbot-model-selector',
                    label: t('Provider / model')
                  }
                ]
              : []),
            {
              field: (
                <Tooltip
                  content={t(
                    'When enabled, the chatbot can automatically open Kiali pages it suggests during a conversation. When disabled, those suggestions appear as links you can open yourself.'
                  )}
                >
                  <Switch
                    aria-label={t('Allow Chatbot to navigate')}
                    data-test="chatbot-always-navigate"
                    id="chatbot-always-navigate"
                    isChecked={alwaysNavigate}
                    onChange={handleAlwaysNavigateChange}
                  />
                </Tooltip>
              ),
              id: 'chatbot-always-navigate',
              label: t('Allow Chatbot to navigate')
            },
            {
              field: (
                <Tooltip
                  content={t(
                    'When enabled, prompts started from Kiali pages (such as Troubleshooting) are placed in the chat input so you can edit them before sending. When disabled, those prompts are sent to the chatbot immediately.'
                  )}
                >
                  <Switch
                    aria-label={t('Review prompts before sending')}
                    data-test="chatbot-review-prompt-before-send"
                    id="chatbot-review-prompt-before-send"
                    isChecked={reviewPromptBeforeSend}
                    onChange={handleReviewPromptBeforeSendChange}
                  />
                </Tooltip>
              ),
              id: 'chatbot-review-prompt-before-send',
              label: t('Review prompts before sending')
            }
          ]}
        />
      </div>
    </Dropdown>
  );
};
