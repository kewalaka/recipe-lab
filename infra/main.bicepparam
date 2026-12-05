using './main.bicep'

param location = 'australiaeast'
param namePrefix = 'recipelab'
param containerImage = readEnvironmentVariable('CONTAINER_IMAGE', 'mcr.microsoft.com/k8se/quickstart:latest')
param fastModelVersion = ''
param smartModelVersion = ''
param modelCapacity = 10
param runtimeEnvJson = readEnvironmentVariable('RUNTIME_ENV_JSON', '[]')
