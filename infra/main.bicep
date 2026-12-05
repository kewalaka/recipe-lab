@description('Azure region for all Recipe Lab resources.')
param location string = 'australiaeast'

@description('Base name prefix for Recipe Lab resources.')
param namePrefix string = 'recipelab'

@description('Container image for the ACA Express app. Defaults to a public placeholder for initial provisioning before GHCR has an image.')
param containerImage string = 'mcr.microsoft.com/k8se/quickstart:latest'

@description('Optional model version override for gpt-5.4-nano. Leave empty to let Azure select the default.')
param fastModelVersion string = ''

@description('Optional model version override for gpt-5.4-mini. Leave empty to let Azure select the default.')
param smartModelVersion string = ''

@description('Capacity (in thousands of tokens per minute) for each AI Foundry model deployment.')
param modelCapacity int = 10

@description('Optional Microsoft Entra user object ID granted operator RBAC (Cognitive Services OpenAI User on Foundry, Monitoring Metrics Publisher on OTLP DCR, and AI Gateway User on AI Gateway).')
param operatorPrincipalId string = ''

@description('JSON-encoded array of existing container env entries (such as secretRef bindings and household settings) to preserve on existing deployments.')
param runtimeEnvJson string = '[]'

@description('JSON-encoded array of existing Container App secrets ({name, value}) to preserve in configuration.secrets on existing deployments.')
@secure()
param runtimeSecretsJson string = ''

var uniqueSuffix = uniqueString(resourceGroup().id)
var identityName = 'id-${namePrefix}'
var storageAccountName = toLower(take('st${namePrefix}${uniqueSuffix}', 24))
var litestreamContainerName = 'litestream'
var heroImagesContainerName = 'hero-images'
var foundryName = toLower(take('aif-${namePrefix}-${uniqueSuffix}', 32))
var aiGatewayName = toLower(take('aigw-${namePrefix}-${uniqueSuffix}', 24))
var logAnalyticsName = 'log-${namePrefix}'
var appInsightsName = 'appi-${namePrefix}'
var otlpDceName = 'dce-${namePrefix}'
var otlpDcrName = 'dcr-${namePrefix}-otlp'
var environmentName = 'cae-${namePrefix}'
var containerAppName = 'ca-${namePrefix}'

var storageBlobDataContributorRoleId = subscriptionResourceId(
  'Microsoft.Authorization/roleDefinitions',
  'ba92f5b4-2d11-453d-a403-e96b0029c9fe'
)
var cognitiveServicesOpenAIUserRoleId = subscriptionResourceId(
  'Microsoft.Authorization/roleDefinitions',
  '5e0bd9bd-7b93-4f28-af87-19fc36ad61bd'
)
var monitoringMetricsPublisherRoleId = subscriptionResourceId(
  'Microsoft.Authorization/roleDefinitions',
  '3913510d-42f4-4e42-8a64-420c390055eb'
)
var aiGatewayUserRoleId = subscriptionResourceId(
  'Microsoft.Authorization/roleDefinitions',
  'caad7a21-134e-43f4-a550-c5ffc17e051c'
)

var managedIdentityResourceId = resourceId('Microsoft.ManagedIdentity/userAssignedIdentities', identityName)
var storageAccountResourceId = resourceId('Microsoft.Storage/storageAccounts', storageAccountName)
var foundryResourceId = resourceId('Microsoft.CognitiveServices/accounts', foundryName)

var otlpTracesEndpoint = '${otlpDce.properties.logsIngestion.endpoint}/datacollectionRules/${otlpDcr.properties.immutableId}/streams/Microsoft-OTLP-Traces/otlp/v1/traces'
var otlpLogsEndpoint = '${otlpDce.properties.logsIngestion.endpoint}/datacollectionRules/${otlpDcr.properties.immutableId}/streams/Microsoft-OTLP-Logs/otlp/v1/logs'
var aiGatewayOpenAiEndpoint = 'https://${aiGateway.properties.frontend.defaultHostname}/default/models/openai/v1/'

// Conservative per-model (scope='resource') rate/token/cost guardrails so aggregate monthly usage across both models
// stays safely inside the 10,000 free requests/month tier:
// - requestRateLimit on a Model resource only supports scope='resource'; 150 requests/day per model across 2 models
//   caps aggregate traffic to <= 9,300 requests per 31-day month.
// - Per-identity 20 requests/minute burst protection prevents short-term spikes.
// - 100,000 tokens/day and $3/month per-model caps enforce token and spend ceilings.
var aiGatewayGuardrailPolicies = [
  {
    type: 'requestRateLimit'
    scope: 'resource'
    count: 150
    period: 'day'
    counterKey: []
  }
  {
    type: 'requestRateLimit'
    scope: 'resource'
    count: 20
    period: 'minute'
    counterKey: [
      'identity'
    ]
  }
  {
    type: 'tokenLimit'
    scope: 'resource'
    count: 100000
    period: 'day'
    counterKey: []
  }
  {
    id: 'model-monthly-cost-cap'
    type: 'costLimit'
    scope: 'resource'
    amount: 3
    period: 'month'
    counterKey: []
  }
]

var baseContainerEnv = [
  { name: 'APP_ENV', value: 'prod' }
  { name: 'PORT', value: '8080' }
  { name: 'PUBLIC_BASE_URL', value: 'https://recipelab.eat' }
  { name: 'DB_PATH', value: '/data/recipelab.db' }
  { name: 'AZURE_CLIENT_ID', value: managedIdentity.outputs.clientId }
  { name: 'AZURE_STORAGE_ACCOUNT', value: storageAccount.outputs.name }
  { name: 'AZURE_LITESTREAM_CONTAINER', value: litestreamContainerName }
  { name: 'AZURE_IMAGES_CONTAINER', value: heroImagesContainerName }
  { name: 'AZURE_OPENAI_ENDPOINT', value: aiGatewayOpenAiEndpoint }
  { name: 'AZURE_OPENAI_MODEL_FAST', value: 'gpt-5.4-nano' }
  { name: 'AZURE_OPENAI_MODEL_SMART', value: 'gpt-5.4-mini' }
  { name: 'OTEL_SERVICE_NAME', value: namePrefix }
  { name: 'OTEL_EXPORTER_OTLP_TRACES_ENDPOINT', value: otlpTracesEndpoint }
  { name: 'OTEL_EXPORTER_OTLP_LOGS_ENDPOINT', value: otlpLogsEndpoint }
  { name: 'APPLICATIONINSIGHTS_CONNECTION_STRING', value: appInsights.outputs.connectionString }
]
var baseContainerEnvNames = map(baseContainerEnv, item => item.name)
var preservedRuntimeEnv = map(
  filter(array(json(runtimeEnvJson)), item => !contains(baseContainerEnvNames, item.name)),
  item =>
    union(
      { name: item.name },
      contains(item, 'secretRef') && item.secretRef != null && !empty(string(item.secretRef))
        ? { secretRef: item.secretRef }
        : {},
      contains(item, 'value') && item.value != null ? { value: item.value } : {}
    )
)
var parsedRuntimeSecrets = empty(runtimeSecretsJson) ? [] : array(json(runtimeSecretsJson))
var preservedRuntimeSecrets = map(
  filter(
    parsedRuntimeSecrets,
    secret =>
      contains(secret, 'name') && secret.name != null && !empty(string(secret.name)) && contains(secret, 'value') && secret.value != null
  ),
  secret => {
    name: string(secret.name)
    value: string(secret.value)
  }
)

module managedIdentity 'br/public:avm/res/managed-identity/user-assigned-identity:0.6.0' = {
  name: 'avm-${identityName}'
  params: {
    name: identityName
    location: location
  }
}

module storageAccount 'br/public:avm/res/storage/storage-account:0.33.2' = {
  name: 'avm-${storageAccountName}'
  params: {
    name: storageAccountName
    location: location
    skuName: 'Standard_LRS'
    kind: 'StorageV2'
    accessTier: 'Hot'
    allowBlobPublicAccess: false
    minimumTlsVersion: 'TLS1_2'
    supportsHttpsTrafficOnly: true
    requireInfrastructureEncryption: false
    publicNetworkAccess: 'Enabled'
    networkAcls: {
      bypass: 'AzureServices'
      defaultAction: 'Allow'
    }
    blobServices: {
      isVersioningEnabled: true
      deleteRetentionPolicyEnabled: true
      deleteRetentionPolicyDays: 14
      containerDeleteRetentionPolicyEnabled: false
      containers: [
        {
          name: litestreamContainerName
          publicAccess: 'None'
        }
        {
          name: heroImagesContainerName
          publicAccess: 'None'
        }
      ]
    }
    roleAssignments: [
      {
        name: guid(storageAccountResourceId, managedIdentityResourceId, storageBlobDataContributorRoleId)
        roleDefinitionIdOrName: 'Storage Blob Data Contributor'
        principalId: managedIdentity.outputs.principalId
        principalType: 'ServicePrincipal'
      }
    ]
  }
}

module foundry 'br/public:avm/res/cognitive-services/account:0.19.3' = {
  name: 'avm-${foundryName}'
  params: {
    name: foundryName
    location: location
    kind: 'AIServices'
    sku: 'S0'
    customSubDomainName: foundryName
    publicNetworkAccess: 'Enabled'
    restrictOutboundNetworkAccess: false
    disableLocalAuth: false
    deployments: [
      {
        name: 'gpt-5.4-nano'
        sku: {
          name: 'GlobalStandard'
          capacity: modelCapacity
        }
        model: union(
          {
            format: 'OpenAI'
            name: 'gpt-5.4-nano'
          },
          empty(fastModelVersion) ? {} : { version: fastModelVersion }
        )
      }
      {
        name: 'gpt-5.4-mini'
        sku: {
          name: 'GlobalStandard'
          capacity: modelCapacity
        }
        model: union(
          {
            format: 'OpenAI'
            name: 'gpt-5.4-mini'
          },
          empty(smartModelVersion) ? {} : { version: smartModelVersion }
        )
      }
    ]
    roleAssignments: concat(
      [
        {
          name: guid(foundryResourceId, managedIdentityResourceId, cognitiveServicesOpenAIUserRoleId)
          roleDefinitionIdOrName: 'Cognitive Services OpenAI User'
          principalId: managedIdentity.outputs.principalId
          principalType: 'ServicePrincipal'
        }
      ],
      !empty(operatorPrincipalId)
        ? [
            {
              name: guid(foundryResourceId, operatorPrincipalId, cognitiveServicesOpenAIUserRoleId)
              roleDefinitionIdOrName: 'Cognitive Services OpenAI User'
              principalId: operatorPrincipalId
              principalType: 'User'
            }
          ]
        : []
    )
  }
}

module logAnalyticsWorkspace 'br/public:avm/res/operational-insights/workspace:0.16.2' = {
  name: 'avm-${logAnalyticsName}'
  params: {
    name: logAnalyticsName
    location: location
    skuName: 'PerGB2018'
    dataRetention: 30
    publicNetworkAccessForIngestion: 'Enabled'
    publicNetworkAccessForQuery: 'Enabled'
  }
}

module appInsights 'br/public:avm/res/insights/component:0.8.0' = {
  name: 'avm-${appInsightsName}'
  params: {
    name: appInsightsName
    location: location
    applicationType: 'web'
    kind: 'web'
    workspaceResourceId: logAnalyticsWorkspace.outputs.resourceId
    retentionInDays: 30
    publicNetworkAccessForIngestion: 'Enabled'
    publicNetworkAccessForQuery: 'Enabled'
  }
}

// Native Bicep resources for Azure Monitor OTLP ingestion and Azure AI Gateway (#52):
// - avm/res/insights/data-collection-endpoint (0.5.1) targets @2023-03-11, forces kind='Linux'|'Windows',
//   and does not output properties.logsIngestion.endpoint.
// - avm/res/insights/data-collection-rule (0.11.0) does not expose directDataSources (otelLogs/otelTraces)
//   or references (applicationInsights) required for native OTLP ingestion.
// - Microsoft.ApiManagement/aigateways@2026-11-01 has no AVM module yet.
resource otlpDce 'Microsoft.Insights/dataCollectionEndpoints@2024-03-11' = {
  name: otlpDceName
  location: location
  properties: {
    description: 'Data Collection Endpoint for Recipe Lab native OTLP traces and logs ingestion.'
    networkAcls: {
      publicNetworkAccess: 'Enabled'
    }
  }
}

// OTLP metrics are intentionally omitted because directDataSources.otelMetrics requires a separate
// Azure Monitor Workspace destination, whereas Recipe Lab and AI Gateway export OTLP traces and logs.
resource otlpDcr 'Microsoft.Insights/dataCollectionRules@2024-03-11' = {
  name: otlpDcrName
  location: location
  properties: {
    description: 'Routes OTLP traces and logs to Application Insights and Log Analytics.'
    dataCollectionEndpointId: otlpDce.id
    references: {
      applicationInsights: [
        {
          resourceId: appInsights.outputs.resourceId
          name: 'applicationInsightsResource'
        }
      ]
    }
    dataSources: {
      otelLogs: [
        {
          name: 'otelLogsDataSource'
          streams: [
            'Microsoft-OTel-Logs'
          ]
          enrichWithResourceAttributes: [
            '*'
          ]
          enrichWithReference: 'applicationInsightsResource'
          replaceResourceIdWithReference: true
        }
      ]
      otelTraces: [
        {
          name: 'otelTracesDataSource'
          streams: [
            'Microsoft-OTel-Traces-Spans'
            'Microsoft-OTel-Traces-Events'
            'Microsoft-OTel-Traces-Resources'
          ]
          enrichWithResourceAttributes: [
            '*'
          ]
          enrichWithReference: 'applicationInsightsResource'
          replaceResourceIdWithReference: true
        }
      ]
    }
    directDataSources: {
      otelLogs: [
        {
          name: 'otelLogsDataSourceDirect'
          streams: [
            'Microsoft-OTel-Logs'
          ]
          enrichWithResourceAttributes: [
            '*'
          ]
          enrichWithReference: 'applicationInsightsResource'
          replaceResourceIdWithReference: true
        }
      ]
      otelTraces: [
        {
          name: 'otelTracesDataSourceDirect'
          streams: [
            'Microsoft-OTel-Traces-Spans'
            'Microsoft-OTel-Traces-Events'
            'Microsoft-OTel-Traces-Resources'
          ]
          enrichWithResourceAttributes: [
            '*'
          ]
          enrichWithReference: 'applicationInsightsResource'
          replaceResourceIdWithReference: true
        }
      ]
    }
    destinations: {
      logAnalytics: [
        {
          workspaceResourceId: logAnalyticsWorkspace.outputs.resourceId
          name: 'logAnalyticsDestination'
        }
      ]
    }
    dataFlows: [
      {
        streams: [
          'Microsoft-OTel-Logs'
          'Microsoft-OTel-Traces-Spans'
          'Microsoft-OTel-Traces-Events'
          'Microsoft-OTel-Traces-Resources'
        ]
        destinations: [
          'logAnalyticsDestination'
        ]
      }
    ]
  }
}

resource otlpDcrRoleAssignmentManagedIdentity 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(otlpDcr.id, managedIdentityResourceId, monitoringMetricsPublisherRoleId)
  scope: otlpDcr
  properties: {
    principalId: managedIdentity.outputs.principalId
    principalType: 'ServicePrincipal'
    roleDefinitionId: monitoringMetricsPublisherRoleId
  }
}

resource otlpDcrRoleAssignmentOperator 'Microsoft.Authorization/roleAssignments@2022-04-01' = if (!empty(operatorPrincipalId)) {
  name: guid(otlpDcr.id, operatorPrincipalId, monitoringMetricsPublisherRoleId)
  scope: otlpDcr
  properties: {
    principalId: operatorPrincipalId
    principalType: 'User'
    roleDefinitionId: monitoringMetricsPublisherRoleId
  }
}

#disable-next-line BCP081
resource aiGateway 'Microsoft.ApiManagement/aigateways@2026-11-01' = {
  name: aiGatewayName
  location: location
  dependsOn: [
    managedIdentity
  ]
  identity: {
    type: 'UserAssigned'
    userAssignedIdentities: {
      '${managedIdentityResourceId}': {}
    }
  }
  properties: {
    publicNetworkAccess: 'Enabled'
  }
}

#disable-next-line BCP081
resource aiGatewayWorkspace 'Microsoft.ApiManagement/aigateways/workspaces@2026-11-01' existing = {
  parent: aiGateway
  name: 'default'
}

#disable-next-line BCP081
resource aiGatewayFoundryProvider 'Microsoft.ApiManagement/aigateways/workspaces/modelProviders@2026-11-01' = {
  parent: aiGatewayWorkspace
  name: 'foundry'
  properties: {
    modelProviderType: 'Foundry'
    displayName: 'Recipe Lab Foundry'
    description: 'Azure AI Foundry backend authenticated with User-Assigned Managed Identity.'
    foundry: {
      endpoint: {
        url: 'https://${foundry.outputs.name}.cognitiveservices.azure.com/'
      }
      resourceIds: [
        foundry.outputs.resourceId
      ]
    }
    authentication: {
      managedIdentity: {
        clientId: managedIdentity.outputs.clientId
        resource: 'https://cognitiveservices.azure.com/'
      }
    }
  }
}

#disable-next-line BCP081
resource aiGatewayModelNano 'Microsoft.ApiManagement/aigateways/workspaces/modelProviders/models@2026-11-01' = {
  parent: aiGatewayFoundryProvider
  name: 'gpt-5.4-nano'
  properties: {
    displayName: 'gpt-5.4-nano'
    description: 'Fast primary recipe extraction model.'
    supportedEndpoints: [
      '/openai/v1/chat/completions'
      '/openai/v1/responses'
    ]
    deployment: union(
      {
        resourceId: '${foundry.outputs.resourceId}/deployments/gpt-5.4-nano'
        modelName: 'gpt-5.4-nano'
      },
      empty(fastModelVersion) ? {} : { modelVersion: fastModelVersion }
    )
    policies: aiGatewayGuardrailPolicies
  }
}

#disable-next-line BCP081
resource aiGatewayModelMini 'Microsoft.ApiManagement/aigateways/workspaces/modelProviders/models@2026-11-01' = {
  parent: aiGatewayFoundryProvider
  name: 'gpt-5.4-mini'
  properties: {
    displayName: 'gpt-5.4-mini'
    description: 'Smart fallback and experiment editing model.'
    supportedEndpoints: [
      '/openai/v1/chat/completions'
      '/openai/v1/responses'
    ]
    deployment: union(
      {
        resourceId: '${foundry.outputs.resourceId}/deployments/gpt-5.4-mini'
        modelName: 'gpt-5.4-mini'
      },
      empty(smartModelVersion) ? {} : { modelVersion: smartModelVersion }
    )
    policies: aiGatewayGuardrailPolicies
  }
}

#disable-next-line BCP081
resource aiGatewayAliasNano 'Microsoft.ApiManagement/aigateways/workspaces/aliases@2026-11-01' = {
  parent: aiGatewayWorkspace
  name: 'gpt-5.4-nano'
  properties: {
    aliasName: 'gpt-5.4-nano'
    description: 'Fast primary recipe extraction model alias.'
    backendModels: [
      {
        resourceId: aiGatewayModelNano.id
      }
    ]
    policies: aiGatewayGuardrailPolicies
  }
}

#disable-next-line BCP081
resource aiGatewayAliasMini 'Microsoft.ApiManagement/aigateways/workspaces/aliases@2026-11-01' = {
  parent: aiGatewayWorkspace
  name: 'gpt-5.4-mini'
  properties: {
    aliasName: 'gpt-5.4-mini'
    description: 'Smart fallback and experiment editing model alias.'
    backendModels: [
      {
        resourceId: aiGatewayModelMini.id
      }
    ]
    policies: aiGatewayGuardrailPolicies
  }
}

#disable-next-line BCP081
resource aiGatewayTelemetryExporter 'Microsoft.ApiManagement/aigateways/workspaces/telemetryExporters@2026-11-01' = {
  parent: aiGatewayWorkspace
  name: 'appinsights'
  dependsOn: [
    otlpDcrRoleAssignmentManagedIdentity
  ]
  properties: {
    telemetryExporterType: 'OpenTelemetry'
    payloadCapture: false
    openTelemetry: {
      logsEndpoint: {
        url: otlpLogsEndpoint
      }
      tracesEndpoint: {
        url: otlpTracesEndpoint
      }
    }
    authentication: {
      managedIdentity: {
        clientId: managedIdentity.outputs.clientId
        resource: 'https://monitor.azure.com'
      }
    }
  }
}

resource aiGatewayRoleAssignmentManagedIdentity 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(aiGateway.id, managedIdentityResourceId, aiGatewayUserRoleId)
  scope: aiGateway
  properties: {
    principalId: managedIdentity.outputs.principalId
    principalType: 'ServicePrincipal'
    roleDefinitionId: aiGatewayUserRoleId
  }
}

resource aiGatewayRoleAssignmentOperator 'Microsoft.Authorization/roleAssignments@2022-04-01' = if (!empty(operatorPrincipalId)) {
  name: guid(aiGateway.id, operatorPrincipalId, aiGatewayUserRoleId)
  scope: aiGateway
  properties: {
    principalId: operatorPrincipalId
    principalType: 'User'
    roleDefinitionId: aiGatewayUserRoleId
  }
}

// Native Bicep resources retained for ACA Express (#47):
// - avm/res/app/managed-environment (0.17.x) targets @2026-01-01, lacks `environmentMode: 'Express'` (@2026-07-01),
//   and unconditionally sets standard-environment properties (`zoneRedundant`, `peerTrafficEncryption`, `workloadProfiles`).
// - avm/res/app/container-app (0.23.1) targets @2026-01-01 and unconditionally sets standard-only properties
//   (`kind: 'containerapps'`, `maxInactiveRevisions`, `stickySessions`, `clientCertificateMode`).
resource environment 'Microsoft.App/managedEnvironments@2026-07-01' = {
  name: environmentName
  location: location
  properties: {
    environmentMode: 'Express'
  }
}

// App-level secrets (ORIGIN_VERIFY_SECRET, SESSION_SECRET, Google OIDC, AGENT_API_TOKEN)
// are never hardcoded in git; they are set initially via `scripts/setup-production.sh` Stage 5
// (`az containerapp secret set` + `update --set-env-vars`).
// Stack deployments (`infra.yml` and `scripts/setup-production.sh` Stage 2) pass the existing container image
// (`containerImage`), existing container env array (`runtimeEnvJson`), and existing secrets array
// (`runtimeSecretsJson`, marked @secure()) so runtime secrets, secretRef bindings, and household settings
// are preserved in-place without triggering ContainerAppSecretRefNotFound.
resource containerApp 'Microsoft.App/containerApps@2026-07-01' = {
  name: containerAppName
  location: location
  identity: {
    type: 'UserAssigned'
    userAssignedIdentities: {
      '${managedIdentityResourceId}': {}
    }
  }
  properties: {
    environmentId: environment.id
    configuration: {
      activeRevisionsMode: 'Single'
      secrets: preservedRuntimeSecrets
      ingress: {
        external: true
        targetPort: 8080
        transport: 'http'
      }
    }
    template: {
      containers: [
        {
          name: 'recipelab'
          image: containerImage
          resources: {
            cpu: json('0.25')
            memory: '0.5Gi'
          }
          env: concat(baseContainerEnv, preservedRuntimeEnv)
        }
      ]
      scale: {
        minReplicas: 0
        maxReplicas: 1
      }
    }
  }
}

output acaAppName string = containerApp.name
output acaOrigin string = 'https://${containerApp.properties.configuration.ingress.fqdn}'
output managedIdentityClientId string = managedIdentity.outputs.clientId
output storageAccountName string = storageAccount.outputs.name
output litestreamContainerName string = litestreamContainerName
output heroImagesContainerName string = heroImagesContainerName
output foundryEndpoint string = 'https://${foundry.outputs.name}.openai.azure.com/openai/v1/'
output aiGatewayName string = aiGateway.name
output aiGatewayEndpoint string = aiGatewayOpenAiEndpoint
output appInsightsName string = appInsights.outputs.name
output otlpTracesEndpoint string = otlpTracesEndpoint
output otlpLogsEndpoint string = otlpLogsEndpoint
