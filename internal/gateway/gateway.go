// Package gateway creates and reuses AWS API Gateway REST APIs that proxy
// requests to a target origin, so the target sees the gateway's IP addresses.
package gateway

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/aws/aws-sdk-go-v2/service/apigateway/types"

	"github.com/r9Mody/curl_proxy/internal/state"
)

// StageName is the deployment stage used for every proxy API.
const StageName = "proxy"

// Manager ensures a gateway exists for an origin and reports its invoke URL.
type Manager struct {
	client *apigateway.Client
	region string
	state  *state.State
}

// NewManager builds a Manager from an AWS config, region and persisted state.
func NewManager(awsCfg aws.Config, region string, st *state.State) *Manager {
	return &Manager{
		client: apigateway.NewFromConfig(awsCfg),
		region: region,
		state:  st,
	}
}

// InvokeBase returns the invoke URL prefix for a gateway, e.g.
// https://{id}.execute-api.{region}.amazonaws.com/{stage}
func (m *Manager) invokeBase(apiID, stage string) string {
	return fmt.Sprintf("https://%s.execute-api.%s.amazonaws.com/%s", apiID, m.region, stage)
}

// Ensure returns the invoke URL base for an origin, creating and deploying a
// new gateway only when none is stored for that origin in the current region.
func (m *Manager) Ensure(ctx context.Context, origin string) (string, error) {
	if g, ok := m.state.Get(m.region, origin); ok {
		return m.invokeBase(g.APIID, g.Stage), nil
	}

	apiID, err := m.create(ctx, origin)
	if err != nil {
		return "", err
	}

	if err := m.state.Set(m.region, origin, state.Gateway{APIID: apiID, Stage: StageName}); err != nil {
		return "", err
	}
	return m.invokeBase(apiID, StageName), nil
}

// create builds the REST API, its root and {proxy+} resources, their ANY
// methods and HTTP_PROXY integrations, and deploys it to a stage.
func (m *Manager) create(ctx context.Context, origin string) (string, error) {
	api, err := m.client.CreateRestApi(ctx, &apigateway.CreateRestApiInput{
		Name:        aws.String("curl_proxy " + origin),
		Description: aws.String("curl_proxy gateway for " + origin),
		EndpointConfiguration: &types.EndpointConfiguration{
			Types: []types.EndpointType{types.EndpointTypeRegional},
		},
	})
	if err != nil {
		return "", fmt.Errorf("creating REST API: %w", err)
	}
	apiID := aws.ToString(api.Id)

	rootID, err := m.rootResourceID(ctx, apiID)
	if err != nil {
		return "", err
	}

	// Root resource: proxies the origin itself ("/").
	if err := m.configureResource(ctx, apiID, rootID, origin, false); err != nil {
		return "", err
	}

	// {proxy+} resource: proxies every path below the origin.
	proxyRes, err := m.client.CreateResource(ctx, &apigateway.CreateResourceInput{
		RestApiId: aws.String(apiID),
		ParentId:  aws.String(rootID),
		PathPart:  aws.String("{proxy+}"),
	})
	if err != nil {
		return "", fmt.Errorf("creating {proxy+} resource: %w", err)
	}
	if err := m.configureResource(ctx, apiID, aws.ToString(proxyRes.Id), origin, true); err != nil {
		return "", err
	}

	if _, err := m.client.CreateDeployment(ctx, &apigateway.CreateDeploymentInput{
		RestApiId: aws.String(apiID),
		StageName: aws.String(StageName),
	}); err != nil {
		return "", fmt.Errorf("deploying gateway: %w", err)
	}

	return apiID, nil
}

// rootResourceID finds the automatically created "/" resource.
func (m *Manager) rootResourceID(ctx context.Context, apiID string) (string, error) {
	out, err := m.client.GetResources(ctx, &apigateway.GetResourcesInput{
		RestApiId: aws.String(apiID),
	})
	if err != nil {
		return "", fmt.Errorf("listing resources: %w", err)
	}
	for _, r := range out.Items {
		if aws.ToString(r.Path) == "/" {
			return aws.ToString(r.Id), nil
		}
	}
	return "", fmt.Errorf("root resource not found for API %s", apiID)
}

// configureResource attaches an ANY method and an HTTP_PROXY integration to a
// resource. When proxy is true the resource is {proxy+} and the greedy path
// parameter is mapped through to the origin.
func (m *Manager) configureResource(ctx context.Context, apiID, resourceID, origin string, proxy bool) error {
	methodInput := &apigateway.PutMethodInput{
		RestApiId:         aws.String(apiID),
		ResourceId:        aws.String(resourceID),
		HttpMethod:        aws.String("ANY"),
		AuthorizationType: aws.String("NONE"),
		ApiKeyRequired:    false,
	}
	uri := origin
	integrationInput := &apigateway.PutIntegrationInput{
		RestApiId:             aws.String(apiID),
		ResourceId:            aws.String(resourceID),
		HttpMethod:            aws.String("ANY"),
		Type:                  types.IntegrationTypeHttpProxy,
		IntegrationHttpMethod: aws.String("ANY"),
		PassthroughBehavior:   aws.String("WHEN_NO_MATCH"),
	}

	if proxy {
		methodInput.RequestParameters = map[string]bool{
			"method.request.path.proxy": true,
		}
		uri = origin + "/{proxy}"
		integrationInput.RequestParameters = map[string]string{
			"integration.request.path.proxy": "method.request.path.proxy",
		}
		integrationInput.CacheKeyParameters = []string{"method.request.path.proxy"}
	}
	integrationInput.Uri = aws.String(uri)

	if _, err := m.client.PutMethod(ctx, methodInput); err != nil {
		return fmt.Errorf("configuring method: %w", err)
	}
	if _, err := m.client.PutIntegration(ctx, integrationInput); err != nil {
		return fmt.Errorf("configuring integration: %w", err)
	}
	return nil
}
