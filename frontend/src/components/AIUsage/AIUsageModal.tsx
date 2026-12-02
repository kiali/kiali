import * as React from 'react';
import { Modal, ModalBody, ModalHeader, ModalVariant } from '@patternfly/react-core';
import { kialiStyle } from 'styles/StyleUtils';
import { t } from 'utils/I18nUtils';
import { AIUsage } from './AIUsage';

type AIUsageModalProps = {
  isOpen: boolean;
  onClose: () => void;
};

const modalBodyStyle = kialiStyle({
  maxHeight: '85vh',
  overflowY: 'auto',
  padding: 0
});

export const AIUsageModal: React.FC<AIUsageModalProps> = ({ isOpen, onClose }) => {
  if (!isOpen) {
    return null;
  }

  return (
    <Modal data-test="ai-usage-modal" isOpen={isOpen} onClose={onClose} variant={ModalVariant.large} width="90%">
      <ModalHeader title={t('AI Usage')} />
      <ModalBody className={modalBodyStyle}>
        <AIUsage />
      </ModalBody>
    </Modal>
  );
};
