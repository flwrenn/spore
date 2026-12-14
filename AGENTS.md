# Review and merge

Follow the [review coverage pilot](.github/review/README.md) for every ready PR, including each layer of a stack. Before merging, [verify coverage from a trusted checkout](.github/review/README.md#verify-locally) for the current head and target, check CI results and resolve review conversations. An agent needs explicit permission to merge.

Keep the [delivery plan's reviews](PLAN.md#delivery-order). Changes to operator interactions need operator review. Authentication, access control and destructive cleanup need a fresh security review before use.
