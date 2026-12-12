---
name: plan-spec-change-implementation
description: This skill is called after changes to the source of truth specifications in specs/ have been made. The goal is to plan the changes that follow from the changes to the specifications.
---

Treat `specs/` as the exclusive source of intentional product logic. Identify the changes made to specs and derive a plan on all changes required to align the logic of the files outside of specs/ to these specifications.

Look at all affected files in this repo and identify all changes that need to be made to align the logic of the codebase with the new specifications. Then, propose a detailed plan for implementing these changes.

If you notice that the specs/ files are not consistent with the intended product logic or are missing important details, propose changes to the specs/ files to make them more complete and accurate. The goal is to ensure that the specifications are a reliable source of truth for the product logic.

Do it like a lead engineer and do not introduce unneccessary complexity or overengineering. Your changes should be nicely combined with the existing code which may mean that you are changing existing content or code, the key being that the resulting logic should align with logic in `specs/`. The resulting code should be high quality, easy to read, understand and maintain, and be like it's coming from a lead engineer.

If simplifications are possible based on the new specification logic, plan these changes as well. Make sure that the resulting code does not contain unneccessary or no longer needed code.
