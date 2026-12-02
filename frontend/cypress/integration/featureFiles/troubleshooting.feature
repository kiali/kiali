@troubleshooting
# don't change first line of this file - the tag is used for the test scripts to identify the test suite
@skip-ossmc

Feature: Kiali Troubleshooting page

  #
  # Troubleshooting is independent of the AI master switch.
  #   - Always reachable from the left menu (/console/troubleshooting)
  #   - Overview shows a Troubleshooting card with critical/warning counts
  #   - Notification center does not surface troubleshooting problems
  #   - Resource links appear in the Resource column
  #
  # Ask / Fix with AI controls are covered by ai_dashboard.feature (flag matrix)
  # and ai_chatbot.feature (chatbot launch from a problem).
  #

  Background:
    Given user is at administrator perspective
    And the troubleshooting scan returns mesh problems

  Scenario: The Troubleshooting page displays detected problems
    When user visits the Troubleshooting page
    Then the Troubleshooting page should show problem "High HTTP 5xx error rate"
    And the Troubleshooting page should show problem "Workload kiali-traffic-generator is misconfigured"

  Scenario: Resource column links navigate to affected resources and Istio checks open in Details
    When user visits the Troubleshooting page
    Then the Troubleshooting page should show a "productpage" resource link to "/namespaces/bookinfo/services/productpage"
    And the Troubleshooting page should show a "kiali-traffic-generator" resource link to "/namespaces/bookinfo/workloads/kiali-traffic-generator"
    And the Troubleshooting page should show a "Prometheus" resource link to "/mesh?meshKiali=true"
    And the Troubleshooting page should show a "reviews" resource link to "/namespaces/bookinfo/istio/networking.istio.io/v1/VirtualService/reviews"
    And Istio object details popover should show check "KIA1107" without inline Ask AI buttons

  Scenario: Hiding and unhiding a troubleshooting problem moves it between visible and hidden views
    When user visits the Troubleshooting page
    And user hides the first troubleshooting problem via row actions
    Then the active hide rules bar should be visible
    When user toggles Show only Hidden troubleshooting problems
    And user unhides the first hidden troubleshooting problem via row actions
    Then the active hide rules bar should not exist

  Scenario: Troubleshooting menu and Overview card are always available
    When user visits the Troubleshooting page
    Then the Troubleshooting page should be shown
    And the Troubleshooting menu item should be visible
    When user visits the overview page
    Then the Overview Troubleshooting card should be visible
    And the Overview Troubleshooting card should show 2 critical and 2 warning
    When user clicks View Troubleshooting on the Overview card
    Then the browser should be on the Troubleshooting page

  Scenario: Notification center does not show troubleshooting problems
    When user visits the Troubleshooting page
    And user opens the notification drawer
    Then the notification drawer should be open
    And the notification drawer should not show the troubleshooting section
    And the notification badge should not show the AI icon
