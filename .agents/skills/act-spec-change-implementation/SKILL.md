---
name: act-spec-change-implementation
description: This skill is called to make planned changes outside of `specs/`.
---

Based on the plan produced by the `plan-spec-change-implementation` skill, make the changes to outside of `specs/` to align the implementation logic to the specifications. Do not introduce any logic that is not described in `specs/`.

If there are any uncertainties or contradictions in the plan or to `specs/`, or there are new unconsidered findings, stop and propose which step we need to go back to; never invent the decision in source.

Do it like a lead engineer and do not introduce unneccessary complexity or overengineering. Your changes should be nicely combined with the existing code which may mean that you are changing existing content or code, the key being that the resulting logic should align with logic in `specs/`. The resulting code should be high quality, easy to read, understand and maintain, and be like it's coming from a lead engineer.

If simplifications are possible based on the implementation plan, do these changes as well, just make sure that the resulting logic aligns with the intended behavior. Make sure that the resulting code does not contain unneccessary or no longer needed code.
