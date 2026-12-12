---
name: act-spec-change
description: This skill is called to make planned changes to `specs/`.
---

Based on the plan produced by the `plan-spec-change` skill, make the exact changes to `specs/` to implement the requested behavior change. Do not make any changes to files outside of `specs/`. Do not make any changes to the plan itself. Do not make any changes to the implementation or tests. Do not make any changes to the specifications that are not part of the plan.

If there are any uncertainties or contradictions in the plan, or there are new unconsidered findings, stop and propose which step we need to go back to; never invent the decision in source.

Do it like a lead engineer and do not introduce unneccessary complexity or overengineering. Merge the changes to `specs/` cleanly with the existings specifications which may mean that you are changing existing specifications without changing the intended behavior. The resulting specifications should be easy to read, understand and maintain.