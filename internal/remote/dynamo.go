// Package remote talks to the DynamoDB table. It is the only package that
// touches the network, and it uses exactly the actions the IAM policy allows:
// PutItem, GetItem, Scan, DescribeTable and DescribeTimeToLive.
package remote

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/Pierorivera1/todo-omarchy/internal/task"
)

// Settings, overridable through the environment.
func Profile() string { return envOr("TODO_AWS_PROFILE", "todo") }
func Table() string   { return envOr("TODO_TABLE", "todos") }

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// Client wraps a DynamoDB client bound to one table.
type Client struct {
	db    *dynamodb.Client
	table string
	cfg   aws.Config
}

// New loads the shared AWS config for the profile (~/.aws/credentials and
// ~/.aws/config). The region comes from the profile unless AWS_REGION is set.
func New(ctx context.Context) (*Client, error) {
	cfg, err := config.LoadDefaultConfig(ctx,
		config.WithSharedConfigProfile(Profile()),
		config.WithRetryMaxAttempts(2),
	)
	if err != nil {
		return nil, fmt.Errorf("load AWS profile %q: %w (see docs/aws/05-configure-each-machine.md)", Profile(), err)
	}
	if cfg.Region == "" {
		return nil, fmt.Errorf("AWS profile %q has no region (add `region = us-east-1` under [profile %s] in ~/.aws/config)", Profile(), Profile())
	}
	return &Client{db: dynamodb.NewFromConfig(cfg), table: Table(), cfg: cfg}, nil
}

// Region is the region the client talks to.
func (c *Client) Region() string { return c.cfg.Region }

// Put writes one task, but only if the stored copy is older (or missing).
// It returns stale=true when DynamoDB already holds the same or a newer
// version, in which case the caller should merge that version instead.
func (c *Client) Put(ctx context.Context, t *task.Task) (stale bool, err error) {
	item, err := attributevalue.MarshalMap(t)
	if err != nil {
		return false, err
	}
	_, err = c.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           &c.table,
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(id) OR updatedAt < :u"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":u": &types.AttributeValueMemberN{Value: strconv.FormatInt(t.UpdatedAt, 10)},
		},
	})
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		return true, nil
	}
	return false, err
}

// Get reads one task (strongly consistent). It returns nil if it doesn't exist.
func (c *Client) Get(ctx context.Context, id string) (*task.Task, error) {
	out, err := c.db.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      &c.table,
		Key:            map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: id}},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil || out.Item == nil {
		return nil, err
	}
	var t task.Task
	if err := attributevalue.UnmarshalMap(out.Item, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// ScanAll reads the whole table. A personal to-do table is a few KB, so this
// is one request (eventually consistent, half the read cost of a strong read).
func (c *Client) ScanAll(ctx context.Context) ([]*task.Task, error) {
	var all []*task.Task
	p := dynamodb.NewScanPaginator(c.db, &dynamodb.ScanInput{TableName: &c.table})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			var t task.Task
			if err := attributevalue.UnmarshalMap(item, &t); err != nil {
				return nil, err
			}
			if t.ID == "" {
				continue
			}
			all = append(all, &t)
		}
	}
	return all, nil
}

// TableInfo is what `todo doctor` reports.
type TableInfo struct {
	Status        string
	ReadCapacity  int64
	WriteCapacity int64
	OnDemand      bool
	ItemCount     int64
	TTLStatus     string
	TTLAttribute  string
}

// Describe returns table metadata and TTL settings.
func (c *Client) Describe(ctx context.Context) (*TableInfo, error) {
	out, err := c.db.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: &c.table})
	if err != nil {
		return nil, err
	}
	info := &TableInfo{Status: string(out.Table.TableStatus)}
	if out.Table.ItemCount != nil {
		info.ItemCount = *out.Table.ItemCount
	}
	if bs := out.Table.BillingModeSummary; bs != nil && bs.BillingMode == types.BillingModePayPerRequest {
		info.OnDemand = true
	}
	if pt := out.Table.ProvisionedThroughput; pt != nil {
		info.ReadCapacity = aws.ToInt64(pt.ReadCapacityUnits)
		info.WriteCapacity = aws.ToInt64(pt.WriteCapacityUnits)
	}
	ttl, err := c.db.DescribeTimeToLive(ctx, &dynamodb.DescribeTimeToLiveInput{TableName: &c.table})
	if err != nil {
		return info, fmt.Errorf("describe TTL: %w", err)
	}
	if d := ttl.TimeToLiveDescription; d != nil {
		info.TTLStatus = string(d.TimeToLiveStatus)
		info.TTLAttribute = aws.ToString(d.AttributeName)
	}
	return info, nil
}

// CheckCredentials resolves the profile's access key (no network call for
// static keys) and returns the key ID for display.
func (c *Client) CheckCredentials(ctx context.Context) (string, error) {
	creds, err := c.cfg.Credentials.Retrieve(ctx)
	if err != nil {
		return "", err
	}
	return creds.AccessKeyID, nil
}
