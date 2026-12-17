/** Only open the game socket on the host that served the private invitation. */
export function websocketHostIsAllowed(
  currentHostname: string,
  configuredDomain: string,
): boolean {
  // Compare hostnames separately from the port assigned by Docker.
  return currentHostname === configuredDomain;
}
