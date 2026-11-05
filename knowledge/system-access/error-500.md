# Error 500 and multi-user access failure

Report HTTP 500 errors and service access failures, including incidents affecting multiple users when the status page shows normal operation.

## What the error means

HTTP 500 indicates that the service could not complete a request because of a server-side error. The code alone does not identify the cause or establish how many users are affected.

## Initial checks

1. Note the affected page or action and the approximate time of the failure.
2. Retry once to check whether the failure persists.
3. If practical, try another browser or device and ask whether another workspace member sees the same issue.
4. Check the service status page for a relevant notice.

If these checks have already been completed, include the results in the report. Repeating the same checks is not required before contacting support.

## Multiple users cannot access the service

Treat a persistent failure affecting several users across browsers or devices, with no known workaround, as an urgent incident for technical review.

Contact support with the available evidence immediately. Missing diagnostic details can be collected afterward; they should not delay reporting a service-blocking incident.

Describe the scope precisely. Several affected coworkers establish a workspace impact, but do not establish an outage affecting every customer.

## The status page shows normal operation

A normal status page does not rule out a new incident or a problem limited to a workspace, region, or request path. Include the status-page observation and the time it was checked with the report.

A customer location or a question about the Asia region is useful investigation context. A regional outage requires confirmation from service monitoring or the incident team.

## Incident report checklist

- Account, organization, or workspace identifier.
- Approximate start time and time zone.
- Affected region or location.
- Failing page or action and HTTP error code.
- Request or correlation ID, if displayed.
- Number of affected users and whether any users remain unaffected.
- Browsers, devices, and troubleshooting already checked.
- Available workaround, if any.
- Business impact and upcoming deadlines.

Use redacted screenshots where helpful. Remove access tokens and sensitive URL parameters.

## Updates and resolution

Technical support investigates the affected scope and determines the next action. Share a confirmed incident reference, cause, workaround, or restoration estimate only when that information is available.

After a fix is reported, verify the original failing action with an affected user before marking the customer's issue resolved.
