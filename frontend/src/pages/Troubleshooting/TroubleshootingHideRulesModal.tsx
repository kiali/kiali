import {
  Button,
  Form,
  FormGroup,
  FormSelect,
  FormSelectOption,
  InputGroup,
  InputGroupItem,
  Label,
  LabelGroup,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  ModalVariant,
  TextInput
} from '@patternfly/react-core';
import { ChatAIActions } from 'actions/ChatAIActions';
import { useKialiDispatch } from 'hooks/redux';
import * as React from 'react';
import { kialiStyle } from 'styles/StyleUtils';
import { PFSpacer } from 'styles/PfSpacer';
import type { TroubleshootingHideRules, TroubleshootingProblem } from 'types/Chatbot';
import { useKialiTranslation } from 'utils/I18nUtils';
import {
  countActiveHideRules,
  getResourceTypeDisplayLabel,
  getRuleDisplayLabel,
  parseTroubleshootingTarget,
  troubleshootingResourceTypeLabels
} from './partitionTroubleshooting';

type Props = {
  hideRules: TroubleshootingHideRules;
  isOpen: boolean;
  onClose: () => void;
  problems: TroubleshootingProblem[];
};

const sectionStyle = kialiStyle({
  display: 'flex',
  flexDirection: 'column',
  gap: PFSpacer.sm,
  marginTop: PFSpacer.md
});

const quickPickStyle = kialiStyle({
  marginTop: PFSpacer.xs
});

export const TroubleshootingHideRulesModal: React.FC<Props> = ({ hideRules, isOpen, onClose, problems }) => {
  const { t } = useKialiTranslation();
  const dispatch = useKialiDispatch();
  const [namespaceInput, setNamespaceInput] = React.useState('');
  const [selectedResourceType, setSelectedResourceType] = React.useState('');

  const resourceTypeLabels = React.useMemo(() => troubleshootingResourceTypeLabels(t), [t]);

  const discoveredNamespaces = React.useMemo(() => {
    const set = new Set<string>();
    problems.forEach(p => {
      if (p.namespace) {
        set.add(p.namespace);
      }
    });
    return Array.from(set).sort((a, b) => a.localeCompare(b));
  }, [problems]);

  const discoveredResourceTypes = React.useMemo(() => {
    const set = new Set<string>();
    problems.forEach(p => {
      const resourceType = p.resource?.type ?? parseTroubleshootingTarget(p).resourceType;
      if (resourceType) {
        set.add(resourceType);
      }
    });
    return Array.from(set).sort((a, b) =>
      getResourceTypeDisplayLabel(a, t).localeCompare(getResourceTypeDisplayLabel(b, t))
    );
  }, [problems, t]);

  const problemTitleById = React.useMemo(() => {
    const map = new Map<string, string>();
    problems.forEach(p => map.set(p.id, p.title || p.problem));
    return map;
  }, [problems]);

  const activeCount = countActiveHideRules(hideRules);
  const quickPickNamespaces = discoveredNamespaces.filter(ns => !hideRules.namespaces.includes(ns));
  const quickPickResourceTypes = discoveredResourceTypes.filter(typeKey => !hideRules.resourceTypes.includes(typeKey));

  const handleHideNamespace = (event?: React.FormEvent): void => {
    event?.preventDefault();
    const ns = namespaceInput.trim();
    if (!ns) {
      return;
    }
    dispatch(ChatAIActions.hideTroubleshootingNamespace(ns));
    setNamespaceInput('');
  };

  const handleHideResourceType = (): void => {
    if (!selectedResourceType) {
      return;
    }
    dispatch(ChatAIActions.hideTroubleshootingResourceType(selectedResourceType));
    setSelectedResourceType('');
  };

  return (
    <Modal data-test="troubleshooting-hide-rules-modal" isOpen={isOpen} onClose={onClose} variant={ModalVariant.medium}>
      <ModalHeader title={t('Manage hidden problems')} />
      <ModalBody>
        <Form onSubmit={handleHideNamespace}>
          <FormGroup fieldId="troubleshooting-hide-namespace" label={t('Hide all problems in a namespace')}>
            <InputGroup>
              <InputGroupItem isFill>
                <TextInput
                  aria-label={t('Namespace to hide')}
                  data-test="troubleshooting-hide-namespace-input"
                  id="troubleshooting-hide-namespace"
                  onChange={(_event, val) => setNamespaceInput(val)}
                  placeholder={t('Enter namespace (e.g. bookinfo)...')}
                  value={namespaceInput}
                />
              </InputGroupItem>
              <InputGroupItem>
                <Button
                  data-test="troubleshooting-hide-namespace-submit"
                  isDisabled={!namespaceInput.trim()}
                  onClick={() => handleHideNamespace()}
                  variant="secondary"
                >
                  {t('Hide namespace')}
                </Button>
              </InputGroupItem>
            </InputGroup>
            {quickPickNamespaces.length > 0 && (
              <LabelGroup aria-label={t('Quick hide namespaces')} className={quickPickStyle} numLabels={4}>
                {quickPickNamespaces.map(ns => (
                  <Label
                    color="blue"
                    data-test={`troubleshooting-quick-hide-ns-${ns}`}
                    isClickable
                    key={ns}
                    onClick={() => dispatch(ChatAIActions.hideTroubleshootingNamespace(ns))}
                    variant="outline"
                  >
                    {`+ ${ns}`}
                  </Label>
                ))}
              </LabelGroup>
            )}
          </FormGroup>

          <FormGroup
            fieldId="troubleshooting-hide-resource-type"
            label={t('Hide all problems for a resource or component type')}
          >
            <InputGroup>
              <InputGroupItem isFill>
                <FormSelect
                  aria-label={t('Resource or component type to hide')}
                  data-test="troubleshooting-hide-type-select"
                  id="troubleshooting-hide-resource-type-select"
                  onChange={(_event, value) => setSelectedResourceType(value)}
                  value={selectedResourceType}
                >
                  <FormSelectOption
                    isPlaceholder
                    key="placeholder"
                    label={t('Select resource or component type...')}
                    value=""
                  />
                  {Object.entries(resourceTypeLabels).map(([typeKey, label]) => (
                    <FormSelectOption
                      isDisabled={hideRules.resourceTypes.includes(typeKey)}
                      key={typeKey}
                      label={label}
                      value={typeKey}
                    />
                  ))}
                </FormSelect>
              </InputGroupItem>
              <InputGroupItem>
                <Button
                  data-test="troubleshooting-hide-type-submit"
                  isDisabled={!selectedResourceType}
                  onClick={handleHideResourceType}
                  variant="secondary"
                >
                  {t('Hide type')}
                </Button>
              </InputGroupItem>
            </InputGroup>
            {quickPickResourceTypes.length > 0 && (
              <LabelGroup aria-label={t('Quick hide resource types')} className={quickPickStyle} numLabels={4}>
                {quickPickResourceTypes.map(typeKey => (
                  <Label
                    color="blue"
                    data-test={`troubleshooting-quick-hide-type-${typeKey}`}
                    isClickable
                    key={typeKey}
                    onClick={() => dispatch(ChatAIActions.hideTroubleshootingResourceType(typeKey))}
                    variant="outline"
                  >
                    {`+ ${getResourceTypeDisplayLabel(typeKey, t)}`}
                  </Label>
                ))}
              </LabelGroup>
            )}
          </FormGroup>
        </Form>

        {activeCount > 0 && (
          <div className={sectionStyle} data-test="troubleshooting-modal-active-rules">
            {hideRules.namespaces.length > 0 && (
              <LabelGroup categoryName={t('Hidden namespaces')}>
                {hideRules.namespaces.map(ns => (
                  <Label
                    closeBtnProps={{ 'aria-label': t('Unhide namespace {{ns}}', { ns }) }}
                    key={`ns-${ns}`}
                    onClose={() => dispatch(ChatAIActions.showTroubleshootingNamespace(ns))}
                  >
                    {ns}
                  </Label>
                ))}
              </LabelGroup>
            )}
            {hideRules.resourceTypes.length > 0 && (
              <LabelGroup categoryName={t('Hidden resource types')}>
                {hideRules.resourceTypes.map(typeKey => (
                  <Label
                    closeBtnProps={{ 'aria-label': t('Unhide resource type {{type}}', { type: typeKey }) }}
                    key={`type-${typeKey}`}
                    onClose={() => dispatch(ChatAIActions.showTroubleshootingResourceType(typeKey))}
                  >
                    {getResourceTypeDisplayLabel(typeKey, t)}
                  </Label>
                ))}
              </LabelGroup>
            )}
            {hideRules.ruleIds.length > 0 && (
              <LabelGroup categoryName={t('Hidden rules')}>
                {hideRules.ruleIds.map(ruleId => (
                  <Label
                    closeBtnProps={{ 'aria-label': t('Unhide rule {{ruleId}}', { ruleId }) }}
                    key={`rule-${ruleId}`}
                    onClose={() => dispatch(ChatAIActions.showTroubleshootingRule(ruleId))}
                  >
                    {getRuleDisplayLabel(ruleId, t)}
                  </Label>
                ))}
              </LabelGroup>
            )}
            {hideRules.problemIds.length > 0 && (
              <LabelGroup categoryName={t('Hidden individual problems')}>
                {hideRules.problemIds.map(id => (
                  <Label
                    closeBtnProps={{ 'aria-label': t('Unhide problem {{id}}', { id }) }}
                    key={`prob-${id}`}
                    onClose={() => dispatch(ChatAIActions.showTroubleshootingProblem(id))}
                  >
                    {problemTitleById.get(id) ?? id}
                  </Label>
                ))}
              </LabelGroup>
            )}
          </div>
        )}
      </ModalBody>
      <ModalFooter>
        <Button data-test="troubleshooting-hide-rules-close" onClick={onClose} variant="primary">
          {t('Done')}
        </Button>
        {activeCount > 0 && (
          <Button
            data-test="troubleshooting-clear-hide-rules"
            onClick={() => dispatch(ChatAIActions.clearTroubleshootingHideRules())}
            variant="link"
          >
            {t('Clear all rules')}
          </Button>
        )}
      </ModalFooter>
    </Modal>
  );
};
