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

@description('Whether to deploy RBAC role assignments for the Managed Identity (requires Role Based Access Control Administrator or Owner on the resource group).')
param assignRbac bool = true

@description('JSON-encoded array of additional runtime container env entries (such as secretRef bindings and household settings) to preserve on existing deployments.')
param runtimeEnvJson string = '[]'

var uniqueSuffix = uniqueString(resourceGroup().id)
var identityName = 'id-${namePrefix}'
var storageAccountName = toLower(take('st${namePrefix}${uniqueSuffix}', 24))
var litestreamContainerName = 'litestream'
var heroImagesContainerName = 'hero-images'
var foundryName = toLower(take('aif-${namePrefix}-${uniqueSuffix}', 32))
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

var managedIdentityResourceId = resourceId('Microsoft.ManagedIdentity/userAssignedIdentities', identityName)
var storageAccountResourceId = resourceId('Microsoft.Storage/storageAccounts', storageAccountName)
var foundryResourceId = resourceId('Microsoft.CognitiveServices/accounts', foundryName)

var baseContainerEnv = [
  { name: 'APP_ENV', value: 'prod' }
  { name: 'PORT', value: '8080' }
  { name: 'PUBLIC_BASE_URL', value: 'https://recipelab.eat' }
  { name: 'DB_PATH', value: '/data/recipelab.db' }
  { name: 'AZURE_CLIENT_ID', value: managedIdentity.outputs.clientId }
  { name: 'AZURE_STORAGE_ACCOUNT', value: storageAccount.outputs.name }
  { name: 'AZURE_LITESTREAM_CONTAINER', value: litestreamContainerName }
  { name: 'AZURE_IMAGES_CONTAINER', value: heroImagesContainerName }
  { name: 'AZURE_OPENAI_ENDPOINT', value: 'https://${foundry.outputs.name}.openai.azure.com/openai/v1/' }
  { name: 'AZURE_OPENAI_MODEL_FAST', value: 'gpt-5.4-nano' }
  { name: 'AZURE_OPENAI_MODEL_SMART', value: 'gpt-5.4-mini' }
]
var baseContainerEnvNames = map(baseContainerEnv, item => item.name)
var preservedRuntimeEnv = filter(array(json(runtimeEnvJson)), item => !contains(baseContainerEnvNames, item.name))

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
    roleAssignments: assignRbac
      ? [
          {
            name: guid(storageAccountResourceId, managedIdentityResourceId, storageBlobDataContributorRoleId)
            roleDefinitionIdOrName: 'Storage Blob Data Contributor'
            principalId: managedIdentity.outputs.principalId
            principalType: 'ServicePrincipal'
          }
        ]
      : []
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
    roleAssignments: assignRbac
      ? [
          {
            name: guid(foundryResourceId, managedIdentityResourceId, cognitiveServicesOpenAIUserRoleId)
            roleDefinitionIdOrName: 'Cognitive Services OpenAI User'
            principalId: managedIdentity.outputs.principalId
            principalType: 'ServicePrincipal'
          }
        ]
      : []
  }
}

// Native Bicep resources retained for ACA Express (#47):
// - avm/res/app/managed-environment (0.17.x) targets @2026-01-01, lacks `environmentMode: 'Express'` (@2026-07-01),
//   and unconditionally sets standard-environment properties (`zoneRedundant`, `peerTrafficEncryption`, `workloadProfiles`).
// - avm/res/app/container-app (0.23.1) targets @2026-01-01 and unconditionally sets `template.terminationGracePeriodSeconds`,
//   which ACA Express rejects with `ExpressTerminationGracePeriodNotSupported` (#37).
resource environment 'Microsoft.App/managedEnvironments@2026-07-01' = {
  name: environmentName
  location: location
  properties: {
    environmentMode: 'Express'
  }
}

// App-level secrets (ORIGIN_VERIFY_SECRET, SESSION_SECRET, Google OIDC, AGENT_API_TOKEN)
// are intentionally NOT declared in configuration.secrets so secret values stay out of IaC.
// Set them via `scripts/setup-production.sh` Stage 5 (`az containerapp secret set` + `update --set-env-vars`).
// Note: ARM PUT replaces template.containers[0].env, so CI deploys via `az containerapp update --image`
// (never Bicep). If you re-run this template on an existing app, pass its current containerImage and
// re-run Stage 5 (`bash scripts/setup-production.sh --from 5`) to re-bind secretref env vars.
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
