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

var uniqueSuffix = uniqueString(resourceGroup().id)
var identityName = 'id-${namePrefix}'
var storageAccountName = toLower(take('st${namePrefix}${uniqueSuffix}', 24))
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

resource managedIdentity 'Microsoft.ManagedIdentity/userAssignedIdentities@2023-01-31' = {
  name: identityName
  location: location
}

resource storageAccount 'Microsoft.Storage/storageAccounts@2023-05-01' = {
  name: storageAccountName
  location: location
  sku: {
    name: 'Standard_LRS'
  }
  kind: 'StorageV2'
  properties: {
    accessTier: 'Hot'
    allowBlobPublicAccess: false
    minimumTlsVersion: 'TLS1_2'
    supportsHttpsTrafficOnly: true
  }
}

resource blobServices 'Microsoft.Storage/storageAccounts/blobServices@2023-05-01' = {
  parent: storageAccount
  name: 'default'
  properties: {
    isVersioningEnabled: true
    deleteRetentionPolicy: {
      enabled: true
      days: 14
    }
  }
}

resource litestreamContainer 'Microsoft.Storage/storageAccounts/blobServices/containers@2023-05-01' = {
  parent: blobServices
  name: 'litestream'
  properties: {
    publicAccess: 'None'
  }
}

resource heroImagesContainer 'Microsoft.Storage/storageAccounts/blobServices/containers@2023-05-01' = {
  parent: blobServices
  name: 'hero-images'
  properties: {
    publicAccess: 'None'
  }
}

resource storageRoleAssignment 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(storageAccount.id, managedIdentity.id, storageBlobDataContributorRoleId)
  scope: storageAccount
  properties: {
    roleDefinitionId: storageBlobDataContributorRoleId
    principalId: managedIdentity.properties.principalId
    principalType: 'ServicePrincipal'
  }
}

resource foundry 'Microsoft.CognitiveServices/accounts@2024-10-01' = {
  name: foundryName
  location: location
  kind: 'AIServices'
  sku: {
    name: 'S0'
  }
  properties: {
    customSubDomainName: foundryName
    publicNetworkAccess: 'Enabled'
  }
}

resource fastModelDeployment 'Microsoft.CognitiveServices/accounts/deployments@2024-10-01' = {
  parent: foundry
  name: 'gpt-5.4-nano'
  sku: {
    name: 'GlobalStandard'
    capacity: modelCapacity
  }
  properties: {
    model: union(
      {
        format: 'OpenAI'
        name: 'gpt-5.4-nano'
      },
      empty(fastModelVersion) ? {} : { version: fastModelVersion }
    )
  }
}

resource smartModelDeployment 'Microsoft.CognitiveServices/accounts/deployments@2024-10-01' = {
  parent: foundry
  name: 'gpt-5.4-mini'
  sku: {
    name: 'GlobalStandard'
    capacity: modelCapacity
  }
  properties: {
    model: union(
      {
        format: 'OpenAI'
        name: 'gpt-5.4-mini'
      },
      empty(smartModelVersion) ? {} : { version: smartModelVersion }
    )
  }
  dependsOn: [
    fastModelDeployment
  ]
}

resource foundryRoleAssignment 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(foundry.id, managedIdentity.id, cognitiveServicesOpenAIUserRoleId)
  scope: foundry
  properties: {
    roleDefinitionId: cognitiveServicesOpenAIUserRoleId
    principalId: managedIdentity.properties.principalId
    principalType: 'ServicePrincipal'
  }
}

// ACA Express environment for fast scale-from-zero cold starts.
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
      '${managedIdentity.id}': {}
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
      terminationGracePeriodSeconds: 30
      containers: [
        {
          name: 'recipelab'
          image: containerImage
          resources: {
            cpu: json('0.25')
            memory: '0.5Gi'
          }
          env: [
            { name: 'APP_ENV', value: 'prod' }
            { name: 'PORT', value: '8080' }
            { name: 'PUBLIC_BASE_URL', value: 'https://recipelab.eat' }
            { name: 'DB_PATH', value: '/data/recipelab.db' }
            { name: 'AZURE_CLIENT_ID', value: managedIdentity.properties.clientId }
            { name: 'AZURE_STORAGE_ACCOUNT', value: storageAccount.name }
            { name: 'AZURE_LITESTREAM_CONTAINER', value: litestreamContainer.name }
            { name: 'AZURE_IMAGES_CONTAINER', value: heroImagesContainer.name }
            { name: 'AZURE_OPENAI_ENDPOINT', value: 'https://${foundryName}.openai.azure.com/openai/v1/' }
            { name: 'AZURE_OPENAI_MODEL_FAST', value: 'gpt-5.4-nano' }
            { name: 'AZURE_OPENAI_MODEL_SMART', value: 'gpt-5.4-mini' }
          ]
        }
      ]
      scale: {
        minReplicas: 0
        maxReplicas: 1
      }
    }
  }
  dependsOn: [
    storageRoleAssignment
    foundryRoleAssignment
  ]
}

output acaAppName string = containerApp.name
output acaOrigin string = 'https://${containerApp.properties.configuration.ingress.fqdn}'
output managedIdentityClientId string = managedIdentity.properties.clientId
output storageAccountName string = storageAccount.name
output litestreamContainerName string = litestreamContainer.name
output heroImagesContainerName string = heroImagesContainer.name
output foundryEndpoint string = 'https://${foundryName}.openai.azure.com/openai/v1/'
