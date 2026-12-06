@description('Azure region for core Recipe Lab resources (ACA, Storage, AI Gateway, App Insights).')
param location string = 'australiaeast'

@description('Azure region for Microsoft Foundry and its project. Defaults to swedencentral for full Foundry evaluation and red-teaming support.')
param foundryLocation string = 'swedencentral'

@description('Base name prefix for Recipe Lab resources.')
param namePrefix string = 'recipelab'

@description('Container image for the ACA Express app. Defaults to a public placeholder for initial provisioning before GHCR has an image.')
param containerImage string = 'mcr.microsoft.com/k8se/quickstart:latest'

@description('Optional model version override for gpt-5.4-nano. Leave empty to let Azure select the default.')
param fastModelVersion string = ''

@description('Optional model version override for gpt-5.4-mini. Leave empty to let Azure select the default.')
param smartModelVersion string = ''

@description('Capacity (in thousands of tokens per minute) for each AI Foundry model deployment.')
param modelCapacity int = 250

@description('Optional Microsoft Entra user object ID granted operator RBAC (Cognitive Services OpenAI User on Foundry and AI Gateway User on AI Gateway).')
param operatorPrincipalId string = ''

@description('Shared secret injected by the Cloudflare Worker in X-Origin-Verify (passed via GitHub Environment Secrets).')
@secure()
param originVerifySecret string = ''

@description('HMAC signing secret for household session cookies (passed via GitHub Environment Secrets).')
@secure()
param sessionSecret string = ''

@description('Static bearer token for AI agent /api/* access (passed via GitHub Environment Secrets).')
@secure()
param agentApiToken string = ''

@description('Google OAuth client secret for household sign-in (passed via GitHub Environment Secrets).')
@secure()
param googleClientSecret string = ''

@description('Google OAuth client ID for household sign-in.')
param googleClientId string = ''

@description('Comma-separated allow-list of household email addresses.')
param allowedEmails string = ''

@description('Household email address attributed to bearer-authenticated agent API requests.')
param agentUserEmail string = ''

var uniqueSuffix = uniqueString(resourceGroup().id)
var identityName = 'id-${namePrefix}'
var storageAccountName = toLower(take('st${namePrefix}${uniqueSuffix}', 24))
var litestreamContainerName = 'litestream'
var heroImagesContainerName = 'hero-images'
var foundryName = toLower(
  take(
    foundryLocation == location
      ? 'aif-${namePrefix}-${uniqueSuffix}'
      : 'aif-${namePrefix}-${take(foundryLocation, 3)}-${uniqueSuffix}',
    32
  )
)
var aiGatewayName = toLower(take('aigw-${namePrefix}-${uniqueSuffix}', 24))
var logAnalyticsName = 'log-${namePrefix}'
var appInsightsName = 'appi-${namePrefix}'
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
var foundryUserRoleId = subscriptionResourceId(
  'Microsoft.Authorization/roleDefinitions',
  '53ca6127-db72-4b80-b1b0-d745d6d5456d'
)
var aiGatewayUserRoleId = subscriptionResourceId(
  'Microsoft.Authorization/roleDefinitions',
  'caad7a21-134e-43f4-a550-c5ffc17e051c'
)

var managedIdentityResourceId = resourceId('Microsoft.ManagedIdentity/userAssignedIdentities', identityName)
var storageAccountResourceId = resourceId('Microsoft.Storage/storageAccounts', storageAccountName)
var foundryResourceId = resourceId('Microsoft.CognitiveServices/accounts', foundryName)

// Native OTLP ingestion endpoints populated on the Application Insights component once
// AzureMonitorWorkspaceIngestionMode is Enabled.
var appInsightsOtlp = any(appInsights.properties)
var otlpMetricsEndpoint = string(appInsightsOtlp.OTLPMetricsEndpoint)
var otlpTracesEndpoint = string(appInsightsOtlp.OTLPTracesEndpoint)
var otlpLogsEndpoint = string(appInsightsOtlp.OTLPLogsEndpoint)
var aiGatewayOpenAiEndpoint = 'https://${aiGateway.properties.frontend.defaultHostname}/default/models/openai/v1/'

// Per-model (scope='resource') rate/token/cost guardrails:
// - requestRateLimit maps to APIM rate-limit-by-key (max renewal-period 300s), so we enforce 60 req/minute per identity.
// - 5,000,000 tokens/day and $3/month per-model caps give seed headroom while keeping a hard monthly spend ceiling.
var aiGatewayGuardrailPolicies = [
  {
    type: 'requestRateLimit'
    scope: 'resource'
    count: 60
    period: 'minute'
    counterKey: [
      'identity'
    ]
  }
  {
    type: 'tokenLimit'
    scope: 'resource'
    count: 5000000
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
  { name: 'AZURE_OPENAI_MODEL_FAST', value: aiGatewayAliasNano.name }
  { name: 'AZURE_OPENAI_MODEL_SMART', value: aiGatewayAliasMini.name }
  { name: 'OTEL_SERVICE_NAME', value: namePrefix }
  { name: 'OTEL_EXPORTER_OTLP_METRICS_ENDPOINT', value: otlpMetricsEndpoint }
  { name: 'OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE', value: 'delta' }
  { name: 'OTEL_EXPORTER_OTLP_METRICS_DEFAULT_HISTOGRAM_AGGREGATION', value: 'base2_exponential_bucket_histogram' }
  { name: 'OTEL_EXPORTER_OTLP_TRACES_ENDPOINT', value: otlpTracesEndpoint }
  { name: 'OTEL_EXPORTER_OTLP_LOGS_ENDPOINT', value: otlpLogsEndpoint }
  { name: 'APPLICATIONINSIGHTS_CONNECTION_STRING', value: appInsights.properties.ConnectionString }
]
var appContainerSecrets = concat(
  empty(originVerifySecret) ? [] : [{ name: 'origin-verify-secret', value: originVerifySecret }],
  empty(sessionSecret) ? [] : [{ name: 'session-secret', value: sessionSecret }],
  empty(agentApiToken) ? [] : [{ name: 'agent-api-token', value: agentApiToken }],
  empty(googleClientSecret) ? [] : [{ name: 'google-client-secret', value: googleClientSecret }]
)
var appContainerEnv = concat(
  empty(originVerifySecret) ? [] : [{ name: 'ORIGIN_VERIFY_SECRET', secretRef: 'origin-verify-secret' }],
  empty(sessionSecret) ? [] : [{ name: 'SESSION_SECRET', secretRef: 'session-secret' }],
  empty(agentApiToken) ? [] : [{ name: 'AGENT_API_TOKEN', secretRef: 'agent-api-token' }],
  empty(googleClientSecret) ? [] : [{ name: 'GOOGLE_CLIENT_SECRET', secretRef: 'google-client-secret' }],
  empty(googleClientId) ? [] : [{ name: 'GOOGLE_CLIENT_ID', value: googleClientId }],
  empty(allowedEmails) ? [] : [{ name: 'ALLOWED_EMAILS', value: allowedEmails }],
  empty(agentUserEmail) ? [] : [{ name: 'AGENT_USER_EMAIL', value: agentUserEmail }]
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
    location: foundryLocation
    kind: 'AIServices'
    sku: 'S0'
    customSubDomainName: foundryName
    allowProjectManagement: true
    managedIdentities: {
      systemAssigned: true
    }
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
            {
              name: guid(foundryResourceId, operatorPrincipalId, foundryUserRoleId)
              roleDefinitionIdOrName: foundryUserRoleId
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

// Native Bicep resources for OTLP-enabled Application Insights and Azure AI Gateway (#52):
// - avm/res/insights/component (0.8.0) does not expose AzureMonitorWorkspaceIngestionMode ('Enabled'),
//   which is required for App Insights managed OTLP endpoints (metrics/logs/traces) and the built-in
//   Azure AI Gateway Monitoring dashboard.
// - Microsoft.ApiManagement/aigateways@2026-11-01 has no AVM module yet.
// Note: Azure creates the managed OTLP Data Collection Rule in an ai_<name>_*_managed resource group
// whose deny assignment blocks Bicep RBAC; Monitoring Metrics Publisher on that managed DCR is granted
// out-of-band via Azure CLI (scripts/setup-production.sh).
resource appInsights 'Microsoft.Insights/components@2020-02-02' = {
  name: appInsightsName
  location: location
  kind: 'web'
  properties: union(
    {
      Application_Type: 'web'
      WorkspaceResourceId: logAnalyticsWorkspace.outputs.resourceId
      RetentionInDays: 30
      publicNetworkAccessForIngestion: 'Enabled'
      publicNetworkAccessForQuery: 'Enabled'
    },
    {
      AzureMonitorWorkspaceIngestionMode: 'Enabled'
    }
  )
}

resource foundryAccount 'Microsoft.CognitiveServices/accounts@2025-06-01' existing = {
  name: foundryName
}

resource foundryProject 'Microsoft.CognitiveServices/accounts/projects@2025-06-01' = {
  parent: foundryAccount
  name: 'recipelab'
  location: foundryLocation
  identity: {
    type: 'SystemAssigned'
  }
  properties: {
    displayName: 'Recipe Lab'
    description: 'Recipe Lab production models, evaluations, and observability.'
  }
  dependsOn: [
    foundry
  ]
}

resource foundryAppInsightsConnection 'Microsoft.CognitiveServices/accounts/connections@2025-06-01' = {
  parent: foundryAccount
  name: appInsightsName
  properties: {
    category: 'AppInsights'
    target: appInsights.id
    authType: 'ApiKey'
    isSharedToAll: true
    credentials: {
      key: appInsights.properties.ConnectionString
    }
    metadata: {
      ApiType: 'Azure'
      ResourceId: appInsights.id
    }
  }
  dependsOn: [
    foundry
  ]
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
  name: 'recipelab-fast'
  properties: {
    aliasName: 'recipelab-fast'
    description: 'Fast primary recipe extraction model alias (currently backed by gpt-5.4-nano).'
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
  name: 'recipelab-smart'
  properties: {
    aliasName: 'recipelab-smart'
    description: 'Smart fallback and experiment editing model alias (currently backed by gpt-5.4-mini).'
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
  properties: {
    telemetryExporterType: 'OpenTelemetry'
    payloadCapture: false
    openTelemetry: {
      metricsEndpoint: {
        url: otlpMetricsEndpoint
      }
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
    telemetry: {
      attributes: [
        {
          source: {
            kind: 'claims'
            value: 'tid'
          }
          signals: ['logs', 'traces', 'metrics']
        }
        {
          source: {
            kind: 'claims'
            value: 'oid'
          }
          signals: ['logs', 'traces', 'metrics']
        }
        {
          source: {
            kind: 'claims'
            value: 'appid'
          }
          signals: ['logs', 'traces']
        }
        {
          source: {
            kind: 'claims'
            value: 'azp'
          }
          signals: ['logs', 'traces']
        }
      ]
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

// ACA Express caps ingress.ipSecurityRestrictions at 10 rules (12+ fail revision provisioning
// with "InvalidRequest: The upstream request was rejected"). These 8 summarized IPv4 CIDRs cover
// all 15 Cloudflare edge ranges (https://www.cloudflare.com/ips-v4/) while blocking ~93% of IPv4
// at Azure ingress before the container wakes and leaving 2 spare rule slots.
// X-Origin-Verify middleware in the Go server blocks any non-Cloudflare traffic within these ranges.
@description('Summarized Cloudflare IPv4 CIDR ranges permitted to reach ACA Express ingress (max 10 rules on ACA Express).')
param allowedIngressCidrs array = [
  '103.16.0.0/12'
  '104.0.0.0/5'
  '131.0.72.0/22'
  '141.101.64.0/18'
  '162.158.0.0/15'
  '172.0.0.0/7'
  '188.0.0.0/6'
  '196.0.0.0/6'
]

var ingressIpSecurityRestrictions = [
  for (cidr, idx) in allowedIngressCidrs: {
    name: 'cloudflare-v4-${idx + 1}'
    description: 'Allow Cloudflare edge IPv4 range'
    ipAddressRange: cidr
    action: 'Allow'
  }
]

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

// App-level secrets (ORIGIN_VERIFY_SECRET, SESSION_SECRET, AGENT_API_TOKEN, GOOGLE_CLIENT_SECRET)
// are never hardcoded in git; they are supplied declaratively from GitHub Environment Secrets
// (production) via @secure() parameters in infra.yml.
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
      secrets: appContainerSecrets
      ingress: {
        external: true
        targetPort: 8080
        transport: 'http'
        ipSecurityRestrictions: ingressIpSecurityRestrictions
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
          probes: [
            {
              type: 'Startup'
              httpGet: {
                path: '/healthz'
                port: 8080
                scheme: 'HTTP'
              }
              initialDelaySeconds: 0
              periodSeconds: 1
              timeoutSeconds: 1
              failureThreshold: 30
            }
            {
              type: 'Readiness'
              httpGet: {
                path: '/healthz'
                port: 8080
                scheme: 'HTTP'
              }
              initialDelaySeconds: 0
              periodSeconds: 1
              timeoutSeconds: 1
              successThreshold: 1
              failureThreshold: 3
            }
          ]
          env: concat(baseContainerEnv, appContainerEnv)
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
output foundryProjectName string = foundryProject.name
output foundryProjectEndpoint string = 'https://${foundry.outputs.name}.services.ai.azure.com/api/projects/${foundryProject.name}'
output aiGatewayName string = aiGateway.name
output aiGatewayEndpoint string = aiGatewayOpenAiEndpoint
output appInsightsName string = appInsights.name
output otlpMetricsEndpoint string = otlpMetricsEndpoint
output otlpTracesEndpoint string = otlpTracesEndpoint
output otlpLogsEndpoint string = otlpLogsEndpoint
