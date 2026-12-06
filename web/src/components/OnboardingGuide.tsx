import React from 'react';
import { useI18n } from '../i18n';
import { EditorialCard } from './EditorialCard';
import { CheckIcon, ChevronRightIcon, SparklesIcon } from './Icons';

interface OnboardingGuideProps {
  hasConnectedDevice: boolean;
  hasSnapshots: boolean;
  onOpenConnectWizard: () => void;
  onStartBackup?: () => void;
  canStartBackup: boolean;
}

export const OnboardingGuide: React.FC<OnboardingGuideProps> = ({
  hasConnectedDevice,
  hasSnapshots,
  onOpenConnectWizard,
  onStartBackup,
  canStartBackup,
}) => {
  const { t } = useI18n();

  if (hasSnapshots) {
    return null;
  }

  const steps = [
    {
      num: '01',
      title: t('onboarding.step1Title'),
      desc: t('onboarding.step1Desc'),
      done: true,
      action: null,
    },
    {
      num: '02',
      title: t('onboarding.step2Title'),
      desc: hasConnectedDevice ? t('onboarding.step2DoneDesc') : t('onboarding.step2Desc'),
      done: hasConnectedDevice,
      action: !hasConnectedDevice ? (
        <button
          type="button"
          className="editorial-btn editorial-btn-primary onboarding-cta-btn"
          onClick={onOpenConnectWizard}
        >
          <span>{t('onboarding.step2Cta')}</span>
          <ChevronRightIcon size={13} />
        </button>
      ) : null,
    },
    {
      num: '03',
      title: t('onboarding.step3Title'),
      desc: t('onboarding.step3Desc'),
      done: hasSnapshots,
      action:
        hasConnectedDevice && canStartBackup && onStartBackup ? (
          <button
            type="button"
            className="editorial-btn editorial-btn-primary onboarding-cta-btn"
            onClick={onStartBackup}
          >
            <SparklesIcon size={13} />
            <span>{t('onboarding.step3Cta')}</span>
          </button>
        ) : null,
    },
  ];

  return (
    <EditorialCard stagger={0} tilt={false} className="onboarding-card">
      <div className="onboarding-head">
        <div>
          <span className="kicker">{t('onboarding.kicker')}</span>
          <h3 className="font-serif-display" style={{ margin: '3px 0 0', fontSize: 18 }}>
            {t('onboarding.title')}
          </h3>
        </div>
        <span className="tag-chip tag-chip-accent font-mono-num">
          {hasConnectedDevice ? '2 / 3' : '1 / 3'}
        </span>
      </div>

      <div className="onboarding-strip">
        {steps.map((step, idx) => {
          const isCurrent =
            (!hasConnectedDevice && idx === 1) || (hasConnectedDevice && !hasSnapshots && idx === 2);
          return (
            <div
              key={step.num}
              className="onboarding-step"
              data-state={step.done ? 'done' : isCurrent ? 'current' : 'pending'}
            >
              <div className="onboarding-step-top">
                <span className="onboarding-step-badge font-mono-num">
                  {step.done ? <CheckIcon size={12} /> : step.num}
                </span>
                <span className="onboarding-step-title">{step.title}</span>
              </div>
              <p className="onboarding-step-desc">{step.desc}</p>
              <div className="onboarding-step-foot">{step.action}</div>
            </div>
          );
        })}
      </div>
    </EditorialCard>
  );
};
