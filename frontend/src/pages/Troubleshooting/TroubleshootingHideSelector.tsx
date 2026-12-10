import {
  MenuToggle,
  Select,
  SelectList,
  SelectOption,
  TextInputGroup,
  TextInputGroupMain
} from '@patternfly/react-core';
import type { MenuToggleElement } from '@patternfly/react-core';
import { ChatAIActions } from 'actions/ChatAIActions';
import { PFColors } from 'components/Pf/PfColors';
import { homeCluster, isMultiCluster, serverConfig } from 'config/ServerConfig';
import { useKialiDispatch, useKialiSelector } from 'hooks/redux';
import * as React from 'react';
import { kialiStyle } from 'styles/StyleUtils';
import { PFSpacer } from 'styles/PfSpacer';
import type { TroubleshootingHideRules, TroubleshootingProblem } from 'types/Chatbot';
import { useKialiTranslation } from 'utils/I18nUtils';
import { parseTroubleshootingTarget, troubleshootingResourceTypeLabels } from './partitionTroubleshooting';

type HideKind = 'cluster' | 'namespace' | 'resourceType';

type Props = {
  hideRules: TroubleshootingHideRules;
  problems: TroubleshootingProblem[];
};

const containerStyle = kialiStyle({
  alignItems: 'center',
  display: 'inline-flex',
  flexWrap: 'nowrap',
  gap: PFSpacer.xs
});

const labelStyle = kialiStyle({
  whiteSpace: 'nowrap'
});

const selectorPairStyle = kialiStyle({
  alignItems: 'center',
  display: 'inline-flex',
  flexWrap: 'nowrap',
  gap: PFSpacer.sm
});

const kindToggleStyle = kialiStyle({
  backgroundColor: PFColors.BackgroundColorSticky,
  borderColor: PFColors.BorderColorLight100,
  maxWidth: '185px',
  minWidth: '150px'
});

const selectListStyle = kialiStyle({
  maxHeight: '350px',
  overflow: 'auto'
});

export const TroubleshootingHideSelector: React.FC<Props> = ({ hideRules, problems }) => {
  const { t } = useKialiTranslation();
  const dispatch = useKialiDispatch();
  const namespaceItems = useKialiSelector(state => state.namespaces.items);
  const activeNamespaces = useKialiSelector(state => state.namespaces.activeNamespaces);

  const [hideKind, setHideKind] = React.useState<HideKind>('namespace');
  const activeKind: HideKind = !isMultiCluster && hideKind === 'cluster' ? 'namespace' : hideKind;
  const [isKindOpen, setIsKindOpen] = React.useState(false);
  const [isValueOpen, setIsValueOpen] = React.useState(false);
  const [textInput, setTextInput] = React.useState('');
  const [focusedIndex, setFocusedIndex] = React.useState<number | null>(null);
  const textInputRef = React.useRef<HTMLInputElement>(null);

  const resourceTypeLabels = React.useMemo(() => troubleshootingResourceTypeLabels(t), [t]);
  const hiddenClusters = React.useMemo(() => hideRules.clusters ?? [], [hideRules.clusters]);

  const availableClusters = React.useMemo(() => {
    const set = new Set<string>();
    Object.keys(serverConfig.clusters ?? {}).forEach(cluster => {
      if (cluster) {
        set.add(cluster);
      }
    });
    if (homeCluster?.name) {
      set.add(homeCluster.name);
    }
    (namespaceItems ?? []).forEach(ns => {
      if (ns.cluster) {
        set.add(ns.cluster);
      }
    });
    problems.forEach(problem => {
      if (problem.cluster) {
        set.add(problem.cluster);
      }
    });
    return Array.from(set)
      .filter(cluster => !hiddenClusters.includes(cluster))
      .sort((a, b) => a.localeCompare(b));
  }, [hiddenClusters, namespaceItems, problems]);

  const availableNamespaces = React.useMemo(() => {
    const set = new Set<string>();
    (namespaceItems ?? []).forEach(ns => {
      if (ns.name) {
        set.add(ns.name);
      }
    });
    (activeNamespaces ?? []).forEach(ns => {
      if (ns.name) {
        set.add(ns.name);
      }
    });
    problems.forEach(problem => {
      const ns = problem.namespace || parseTroubleshootingTarget(problem).namespace;
      if (ns) {
        set.add(ns);
      }
    });
    return Array.from(set)
      .filter(ns => !hideRules.namespaces.includes(ns))
      .sort((a, b) => a.localeCompare(b));
  }, [activeNamespaces, hideRules.namespaces, namespaceItems, problems]);

  const isTypeahead = activeKind === 'namespace' || activeKind === 'cluster';
  const availableTextOptions = activeKind === 'cluster' ? availableClusters : availableNamespaces;
  const hiddenTextList = activeKind === 'cluster' ? hiddenClusters : hideRules.namespaces;

  const filteredTextOptions = React.useMemo(() => {
    const query = textInput.trim().toLowerCase();
    if (!query) {
      return availableTextOptions;
    }
    return availableTextOptions.filter(option => option.toLowerCase().includes(query));
  }, [availableTextOptions, textInput]);

  const commitTextHide = (raw: string): void => {
    const trimmed = raw.trim();
    if (!trimmed) {
      return;
    }
    const canonical = availableTextOptions.find(opt => opt.toLowerCase() === trimmed.toLowerCase()) ?? trimmed;
    if (!hiddenTextList.includes(canonical)) {
      if (activeKind === 'cluster') {
        dispatch(ChatAIActions.hideTroubleshootingCluster(canonical));
      } else {
        dispatch(ChatAIActions.hideTroubleshootingNamespace(canonical));
      }
    }
    setTextInput('');
    setFocusedIndex(null);
    setIsValueOpen(false);
  };

  const handleTypeaheadKeyDown = (event: React.KeyboardEvent): void => {
    if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
      if (filteredTextOptions.length === 0) {
        return;
      }
      event.preventDefault();
      if (!isValueOpen) {
        setIsValueOpen(true);
        setFocusedIndex(0);
        return;
      }
      if (event.key === 'ArrowUp') {
        setFocusedIndex(prev => (prev === null || prev === 0 ? filteredTextOptions.length - 1 : prev - 1));
      } else {
        setFocusedIndex(prev => (prev === null || prev >= filteredTextOptions.length - 1 ? 0 : prev + 1));
      }
    } else if (event.key === 'Enter') {
      event.preventDefault();
      event.stopPropagation();
      if (isValueOpen && focusedIndex !== null && filteredTextOptions[focusedIndex]) {
        commitTextHide(filteredTextOptions[focusedIndex]);
      } else if (textInput.trim()) {
        commitTextHide(textInput);
      }
    } else if (event.key === 'Escape') {
      setIsValueOpen(false);
      setFocusedIndex(null);
    }
  };

  const kindLabel =
    activeKind === 'cluster' ? t('Cluster') : activeKind === 'namespace' ? t('Namespace') : t('Resource / Component');

  const kindToggle = (toggleRef: React.Ref<MenuToggleElement>): React.ReactNode => (
    <MenuToggle
      className={kindToggleStyle}
      data-test="troubleshooting-hide-kind-toggle"
      id="troubleshooting-hide-kind-toggle"
      isExpanded={isKindOpen}
      onClick={() => setIsKindOpen(prev => !prev)}
      ref={toggleRef}
    >
      {kindLabel}
    </MenuToggle>
  );

  const typeaheadToggle = (toggleRef: React.Ref<MenuToggleElement>): React.ReactNode => (
    <MenuToggle
      data-test={
        activeKind === 'cluster' ? 'troubleshooting-hide-cluster-toggle' : 'troubleshooting-hide-namespace-toggle'
      }
      id={activeKind === 'cluster' ? 'troubleshooting-hide-cluster-toggle' : 'troubleshooting-hide-namespace-toggle'}
      isExpanded={isValueOpen}
      onClick={() => {
        setIsValueOpen(prev => !prev);
        textInputRef.current?.focus();
      }}
      ref={toggleRef}
      variant="typeahead"
    >
      <TextInputGroup isPlain>
        <TextInputGroupMain
          aria-controls="troubleshooting-hide-typeahead-listbox"
          aria-label={activeKind === 'cluster' ? t('Cluster to hide') : t('Namespace to hide')}
          autoComplete="off"
          data-test={
            activeKind === 'cluster' ? 'troubleshooting-hide-cluster-input' : 'troubleshooting-hide-namespace-input'
          }
          id={activeKind === 'cluster' ? 'troubleshooting-hide-cluster-input' : 'troubleshooting-hide-namespace-input'}
          innerRef={textInputRef}
          isExpanded={isValueOpen}
          onChange={(_event, val) => {
            setTextInput(val);
            setFocusedIndex(null);
            setIsValueOpen(true);
          }}
          onClick={() => {
            setIsValueOpen(true);
            textInputRef.current?.focus();
          }}
          onKeyDown={handleTypeaheadKeyDown}
          placeholder={activeKind === 'cluster' ? t('Hide cluster...') : t('Hide namespace...')}
          role="combobox"
          value={textInput}
        />
      </TextInputGroup>
    </MenuToggle>
  );

  const resourceTypeToggle = (toggleRef: React.Ref<MenuToggleElement>): React.ReactNode => (
    <MenuToggle
      data-test="troubleshooting-hide-type-toggle"
      id="troubleshooting-hide-type-toggle"
      isExpanded={isValueOpen}
      onClick={() => setIsValueOpen(prev => !prev)}
      ref={toggleRef}
    >
      {t('Select resource or component')}
    </MenuToggle>
  );

  const trimmedInput = textInput.trim();
  const hasExactMatch = filteredTextOptions.some(option => option.toLowerCase() === trimmedInput.toLowerCase());

  return (
    <div className={containerStyle} data-test="troubleshooting-hide-selector">
      <span className={labelStyle}>{t('Hide:')}</span>
      <div className={selectorPairStyle}>
        <Select
          aria-label={t('Hide filter type')}
          id="troubleshooting-hide-kind-select"
          isOpen={isKindOpen}
          onOpenChange={setIsKindOpen}
          onSelect={(_event, value) => {
            const nextKind = value as HideKind;
            if (nextKind !== activeKind) {
              setHideKind(nextKind);
              setTextInput('');
              setFocusedIndex(null);
              setIsValueOpen(false);
            }
            setIsKindOpen(false);
          }}
          selected={activeKind}
          toggle={kindToggle}
        >
          <SelectList>
            {isMultiCluster && (
              <SelectOption
                data-test="troubleshooting-hide-kind-cluster"
                id="hide-kind-cluster"
                isSelected={activeKind === 'cluster'}
                value="cluster"
              >
                {t('Cluster')}
              </SelectOption>
            )}
            <SelectOption
              data-test="troubleshooting-hide-kind-namespace"
              id="hide-kind-namespace"
              isSelected={activeKind === 'namespace'}
              value="namespace"
            >
              {t('Namespace')}
            </SelectOption>
            <SelectOption
              data-test="troubleshooting-hide-kind-resourceType"
              id="hide-kind-resourceType"
              isSelected={activeKind === 'resourceType'}
              value="resourceType"
            >
              {t('Resource / Component')}
            </SelectOption>
          </SelectList>
        </Select>

        {isTypeahead ? (
          <Select
            aria-label={activeKind === 'cluster' ? t('Cluster to hide') : t('Namespace to hide')}
            className={selectListStyle}
            id={
              activeKind === 'cluster' ? 'troubleshooting-hide-cluster-select' : 'troubleshooting-hide-namespace-select'
            }
            isOpen={isValueOpen}
            onOpenChange={setIsValueOpen}
            onSelect={(_event, value) => {
              if (value && value !== 'no_results') {
                commitTextHide(String(value));
              }
            }}
            shouldFocusFirstItemOnOpen={false}
            toggle={typeaheadToggle}
          >
            <SelectList
              data-test={
                activeKind === 'cluster' ? 'troubleshooting-hide-cluster-list' : 'troubleshooting-hide-namespace-list'
              }
              id="troubleshooting-hide-typeahead-listbox"
            >
              {filteredTextOptions.map((option, index) => (
                <SelectOption
                  data-test={
                    activeKind === 'cluster'
                      ? `troubleshooting-hide-cluster-option-${option}`
                      : `troubleshooting-hide-ns-option-${option}`
                  }
                  id={`hide-${activeKind}-${option}`}
                  isFocused={focusedIndex === index}
                  key={option}
                  value={option}
                >
                  {option}
                </SelectOption>
              ))}
              {trimmedInput && !hasExactMatch && !hiddenTextList.includes(trimmedInput) && (
                <SelectOption data-test="troubleshooting-hide-custom" id="hide-custom" value={trimmedInput}>
                  {t('Hide "{{value}}"', { value: trimmedInput })}
                </SelectOption>
              )}
              {filteredTextOptions.length === 0 && !trimmedInput && (
                <SelectOption id="hide-empty" isDisabled key="hide-empty" value="no_results">
                  {activeKind === 'cluster' ? t('No clusters found') : t('No namespaces found')}
                </SelectOption>
              )}
            </SelectList>
          </Select>
        ) : (
          <Select
            aria-label={t('Resource or component type to hide')}
            className={selectListStyle}
            id="troubleshooting-hide-type-select"
            isOpen={isValueOpen}
            onOpenChange={setIsValueOpen}
            onSelect={(_event, value) => {
              if (value) {
                const typeKey = String(value);
                if (!hideRules.resourceTypes.includes(typeKey)) {
                  dispatch(ChatAIActions.hideTroubleshootingResourceType(typeKey));
                }
              }
              setIsValueOpen(false);
            }}
            selected={hideRules.resourceTypes}
            toggle={resourceTypeToggle}
          >
            <SelectList data-test="troubleshooting-hide-type-list">
              {Object.entries(resourceTypeLabels).map(([typeKey, label]) => (
                <SelectOption
                  data-test={`troubleshooting-hide-type-option-${typeKey}`}
                  id={`hide-type-${typeKey}`}
                  isDisabled={hideRules.resourceTypes.includes(typeKey)}
                  key={typeKey}
                  value={typeKey}
                >
                  {label}
                </SelectOption>
              ))}
            </SelectList>
          </Select>
        )}
      </div>
    </div>
  );
};
