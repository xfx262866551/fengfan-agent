package container

import (
	"database/sql"
	"io"

	"github.com/redis/go-redis/v9"
	"go.uber.org/dig"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/infrastructure/docparser"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/stream"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// registerInfraModule wires the PhaseInfra lifecycle module: resource cleaner, config, database, Redis, goroutine pool, retrieval engine registry and external service clients.
// The body was moved verbatim from BuildContainer (P3-03); statement order
// inside the module is significant because dig Invoke calls require every
// provider they reach to be registered earlier.
func registerInfraModule(container *dig.Container, env *buildEnv) {
	ctx := env.ctx
	// Register resource cleaner for proper cleanup of resources
	must(container.Provide(NewResourceCleaner, dig.As(new(interfaces.ResourceCleaner))))

	// Core infrastructure configuration
	logger.Debugf(ctx, "[Container] Registering core infrastructure...")
	must(container.Provide(config.LoadConfig))
	must(container.Provide(initLangfuse))
	must(container.Provide(initDatabase))
	must(container.Provide(initFileService))
	must(container.Provide(initRedisClient))
	must(container.Provide(initAntsPool))

	must(container.Invoke(registerLangfuseCleanup))

	// Register goroutine pool cleanup handler
	must(container.Invoke(registerPoolCleanup))

	// Initialize retrieval engine registry for search capabilities
	logger.Debugf(ctx, "[Container] Registering retrieval engine registry...")
	must(container.Provide(initRetrieveEngineRegistry))

	// External service clients
	logger.Debugf(ctx, "[Container] Registering external service clients...")
	must(container.Provide(initDocReaderClient))
	must(container.Provide(docparser.NewImageResolver))
	must(container.Provide(initOllamaService))
	must(container.Provide(initNeo4jClient))
	must(container.Provide(func(cleaner interfaces.ResourceCleaner, rdb *redis.Client) (interfaces.StreamManager, error) {
		mgr, err := stream.NewStreamManagerWithRedis(rdb)
		if err != nil {
			return nil, err
		}
		if closer, ok := mgr.(io.Closer); ok {
			registerFinalStageCleanup(cleaner, "StreamManager", closer.Close)
		}
		return mgr, nil
	}))
	logger.Debugf(ctx, "[Container] Initializing DuckDB...")
	must(container.Provide(func(cleaner interfaces.ResourceCleaner) (*sql.DB, error) {
		db, err := NewDuckDB()
		if err != nil {
			return nil, err
		}
		if db != nil {
			registerFinalStageCleanup(cleaner, "DuckDB", db.Close)
		}
		return db, nil
	}))
	logger.Debugf(ctx, "[Container] DuckDB registered")

}
