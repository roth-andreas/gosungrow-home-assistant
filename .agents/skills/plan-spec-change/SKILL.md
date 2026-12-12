---
name: plan-spec-change
description: Produce a drift-safe, read-only plan for changing GoSungrow's authoritative specifications. Use when the user invokes plan-spec-change or $plan-spec-change, or asks to review a specification change before replying "do this". Never modify files or inspect implementation source.
---

# Plan Spec Change

Treat `specs/` as the exclusive source of intentional product logic. Produce an exact plan for review; do not edit specifications or implementation.

Consider how a lead engineer would implement the requested behavior change in `specs/` without introducing drift or accidental changes. If there are uncertainties or contradictions, list those to the user.

Make a plan for the exact changes to make in `specs/` to achieve the requested behavior change. Make sure that the plan does not overengineer or underengineer the solution. If there are multiple ways to achieve the requested behavior change, propose the most robust and long-term solution. Do not propose changes that would lead to inintended behavior change. Consider that there are many users for which the current state of this app is working fine and these should not be negatively impacted by the proposed changes.

The plan should also contain the test cases to add to the specifications.
