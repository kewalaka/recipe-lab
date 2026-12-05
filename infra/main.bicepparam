using './main.bicep'

param location = 'australiaeast'
param namePrefix = 'recipelab'
param containerImage = readEnvironmentVariable('CONTAINER_IMAGE', 'mcr.microsoft.com/k8se/quickstart:latest')
param fastModelVersion = ''
param smartModelVersion = ''
param modelCapacity = 10
param operatorPrincipalId = readEnvironmentVariable('OPERATOR_PRINCIPAL_ID', '')
param runtimeEnvJson = readEnvironmentVariable('RUNTIME_ENV_JSON', '[]')
param runtimeSecretsJson = readEnvironmentVariable('RUNTIME_SECRETS_JSON', '')
