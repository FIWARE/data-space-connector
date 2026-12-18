/** UI copy of S7 Review's Secrets section, apart from the component so fast refresh keeps working. */

/** Heading of Review's section. */
export const SECRETS_SECTION = 'Secrets'
/** What the section lists, and that no value ever passes through the tool. */
export const SECRETS_HINT = 'The Secrets the release reads. The tool never creates or reads one.'
/** Badge of a Secret the user creates in the namespace before installing. */
export const USER_CREATES = 'create before installing'
/** Badge of a class-A Secret the chart creates itself. */
export const CHART_CREATES = 'created by the chart'
/** What a chart-created Secret's badge explains. */
export const CHART_CREATES_HINT = "Created once by the chart's setup Job, never rotated."
