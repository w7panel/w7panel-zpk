import { createManifestTypeRegistry } from './manifest-type-registry';
import { dockerManifestType, lightManifestType } from './docker-manifest';
import { helmManifestType, metricsPluginManifestType } from './helm-manifest';
import { traditionManifestType } from './tradition-manifest';
import { appPluginManifestType } from './plugin-app-manifest';
import { systemImageManifestType } from './system-image-manifest';
import { cloudDesktopManifestType } from './cloud-desktop-manifest';
import { gatewayPluginManifestType } from './gateway-plugin-manifest';

// Add a module and register its descriptor here. The editor has no type-specific dispatch table.
export const manifestTypes = createManifestTypeRegistry([
    dockerManifestType, helmManifestType, traditionManifestType, appPluginManifestType,
    systemImageManifestType, cloudDesktopManifestType, gatewayPluginManifestType,
    metricsPluginManifestType, lightManifestType,
]);

export const getManifestType = type => manifestTypes.get(type);
