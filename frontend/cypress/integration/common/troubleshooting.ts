import { Given, Then, When } from '@badeball/cypress-cucumber-preprocessor';
import { mockTroubleshootingProblems } from './troubleshooting_mocks';

/**
 * Cypress steps for the standalone Troubleshooting page (/console/troubleshooting),
 * Overview Troubleshooting card, and left-nav entry.
 *
 * These do not require AI / chat to be enabled. Fix it with AI gating is covered
 * in ai_dashboard.feature; chatbot launch from a problem row is covered in ai_chatbot.feature.
 */

Given('the troubleshooting scan returns mesh problems', () => {
  cy.window().then(win => {
    win.sessionStorage.removeItem('kiali-troubleshooting-hidden-rules');
  });
  cy.intercept('POST', '**/api/ai/troubleshooting', {
    statusCode: 200,
    body: mockTroubleshootingProblems
  }).as('troubleshootingScan');
});

When('user visits the Troubleshooting page', () => {
  cy.visit({
    url: `${Cypress.config('baseUrl')}/console/troubleshooting`,
    qs: { refresh: '0' }
  });
  cy.wait('@troubleshootingScan', { timeout: 15000 });
  cy.get('[data-test="troubleshooting-page"]', { timeout: 10000 }).should('be.visible');
  cy.get('[data-test="ai-troubleshooting"]', { timeout: 15000 }).should('be.visible');
});

Then('the Troubleshooting page should be shown', () => {
  cy.get('[data-test="troubleshooting-page"]', { timeout: 10000 }).should('be.visible');
  cy.get('[data-test="ai-troubleshooting"]').should('be.visible');
});

Then('the browser should be on the Troubleshooting page', () => {
  cy.location('pathname', { timeout: 10000 }).should('match', /\/(console|ossmconsole)\/troubleshooting$/);
});

Then('the Troubleshooting page should show problem {string}', (problemText: string) => {
  cy.get('[data-test="ai-troubleshooting"]').should('contain.text', problemText);
});

Then(
  'the Troubleshooting page should show a {string} resource link to {string}',
  (resourceLabel: string, href: string) => {
    cy.contains(
      '[data-test="ai-troubleshooting"] td[data-label="Resource"] a, [data-test="ai-troubleshooting"] td[data-label="Resource"] button',
      resourceLabel
    )
      .should('be.visible')
      .and($el => {
        const actual = $el.attr('href') || $el.attr('data-href') || '';
        expect(actual).to.include(href);
      });
  }
);

Then('Istio object details popover should show check {string} without inline Ask AI buttons', (code: string) => {
  cy.get('[data-test="troubleshooting-list-details"]').last().click();
  cy.get('[data-test="ai-troubleshooting-check"]').should('contain.text', code);
  cy.get('[data-test="ai-troubleshooting-check"] [data-test="ai-troubleshooting-fix-with-ai"]').should('not.exist');
});

When('user hides the first troubleshooting problem via row actions', () => {
  cy.get('[data-test="ai-troubleshooting"] tbody tr').first().find('button[aria-label="Kebab toggle"]').click();
  cy.contains('button, [role="menuitem"]', 'Hide this problem').click();
});

Then('the active hide rules bar should be visible', () => {
  cy.get('[data-test="troubleshooting-active-hide-rules"]').should('be.visible');
});

When('user toggles Show only Hidden troubleshooting problems', () => {
  cy.get('[data-test="troubleshooting-list-show-ignored"]').click();
});

When('user unhides the first hidden troubleshooting problem via row actions', () => {
  cy.get('[data-test="ai-troubleshooting"] tbody tr').first().find('button[aria-label="Kebab toggle"]').click();
  cy.contains('button, [role="menuitem"]', 'Unhide this problem').click();
});

Then('the active hide rules bar should not exist', () => {
  cy.get('[data-test="troubleshooting-active-hide-rules"]').should('not.exist');
});

Then('the Troubleshooting menu item should be visible', () => {
  // Menu Link id comes from routes.tsx nav item id="troubleshooting".
  cy.get('#troubleshooting', { timeout: 10000 }).should('be.visible').and('contain.text', 'Troubleshooting');
});

When('user visits the overview page', () => {
  cy.visit({
    url: `${Cypress.config('baseUrl')}/console/overview`,
    qs: { refresh: '0' }
  });
});

Then('the Overview Troubleshooting card should be visible', () => {
  cy.get('[data-test="overview-troubleshooting-card"]', { timeout: 15000 }).should('be.visible');
});

Then(
  'the Overview Troubleshooting card should show {int} critical and {int} warning',
  (critical: number, warning: number) => {
    cy.get('[data-test="overview-troubleshooting-critical"]', { timeout: 10000 }).should(
      'contain.text',
      String(critical)
    );
    cy.get('[data-test="overview-troubleshooting-warning"]').should('contain.text', String(warning));
  }
);

When('user clicks View Troubleshooting on the Overview card', () => {
  cy.get('[data-test="overview-troubleshooting-view-link"]', { timeout: 10000 }).click();
});

When('user opens the notification drawer', () => {
  cy.get('[data-test="notifications-badge"]').first().click();
});

Then('the notification drawer should be open', () => {
  cy.get('.pf-v6-c-page__drawer > .pf-v6-c-drawer').should('have.class', 'pf-m-expanded');
});

Then('the notification drawer should be closed', () => {
  cy.get('.pf-v6-c-page__drawer > .pf-v6-c-drawer').should('not.have.class', 'pf-m-expanded');
});

Then('the notification drawer should not show the troubleshooting section', () => {
  cy.get('[data-test="troubleshooting-notification-section"]').should('not.exist');
  cy.get('[data-test="troubleshooting-notification-link"]').should('not.exist');
});

Then('the notification badge should not show the AI icon', () => {
  cy.get('[data-test="notifications-ai-icon"]').should('not.exist');
  cy.get('[data-test="notifications-troubleshooting-icon"]').should('not.exist');
});

// Fix it with AI (InteractAI) on troubleshooting rows
Then('the Fix it with AI button on troubleshooting problems should be enabled', () => {
  cy.get('[data-test="ai-troubleshooting-fix-with-ai"]', { timeout: 10000 }).first().should('not.be.disabled');
});

Then('the Fix it with AI button on troubleshooting problems should be disabled', () => {
  cy.get('[data-test="ai-troubleshooting-fix-with-ai"]', { timeout: 10000 }).first().should('be.disabled');
});

Then('the Fix it with AI button on troubleshooting problems should not exist', () => {
  cy.get('[data-test="ai-troubleshooting-fix-with-ai"]').should('not.exist');
});

Then('the Fix it with AI button should be available on troubleshooting problems', () => {
  cy.get('[data-test="ai-troubleshooting-fix-with-ai"]', { timeout: 10000 })
    .first()
    .should('be.visible')
    .and('not.be.disabled')
    .and('have.attr', 'aria-label', 'Fix it with AI');
});
