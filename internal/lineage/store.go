package lineage

import "github.com/ChenXu233/Chiral-Recall/internal/types"

// Store persists request-DAG nodes. SQLiteStore implements it.
type Store interface {
	SaveNode(node *types.RequestNode) error
	GetNode(requestID string) (*types.RequestNode, error)
	UpdateNodeUsage(requestID string, promptTokens, cacheHitTokens, outputTokens int) error
	ListSessionNodes(sessionID string) ([]*types.RequestNode, error)
}
