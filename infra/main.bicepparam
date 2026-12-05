using './main.bicep'

param location = 'australiaeast'
param namePrefix = 'recipelab'
param containerImage = readEnvironmentVariable('CONTAINER_IMAGE', 'mcr.microsoft.com/k8se/quickstart:latest')
param fastModelVersion = ''
param smartModelVersion = ''
param modelCapacity = 250
param operatorPrincipalId = readEnvironmentVariable('OPERATOR_PRINCIPAL_ID', '')
param originVerifySecret = readEnvironmentVariable('ORIGIN_VERIFY_SECRET', '')
param sessionSecret = readEnvironmentVariable('SESSION_SECRET', '')
param agentApiToken = readEnvironmentVariable('AGENT_API_TOKEN', '')
param googleClientSecret = readEnvironmentVariable('GOOGLE_CLIENT_SECRET', '')
param googleClientId = readEnvironmentVariable('GOOGLE_CLIENT_ID', '')
param allowedEmails = readEnvironmentVariable('ALLOWED_EMAILS', '')
param agentUserEmail = readEnvironmentVariable('AGENT_USER_EMAIL', '')
