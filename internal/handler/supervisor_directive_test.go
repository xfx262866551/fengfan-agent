package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSupervisorDirectiveConcurrentCompleteHTTP(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.SupervisorDirective{}, &types.DirectiveEvent{}))
	repo := repository.NewSupervisorDirectiveRepository(db)
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: 11, UserID: "sender"})
	require.NoError(t, repo.CreateDirective(ctx, &types.SupervisorDirective{
		ID: "d1", SenderUserID: "sender", Status: types.DirectiveStatusReplied, Content: "original",
	}))
	svc := service.NewSupervisorDirectiveServiceForContainer(repo, nil, nil, nil, nil)
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	router.POST("/:directive_id/complete", handler.NewSupervisorDirectiveHandler(svc).CompleteDirective)

	start := make(chan struct{})
	codes := make(chan int, 4)
	for range 4 {
		go func() {
			req := httptest.NewRequest(http.MethodPost, "/d1/complete", nil).WithContext(ctx)
			w := httptest.NewRecorder()
			<-start
			router.ServeHTTP(w, req)
			codes <- w.Code
		}()
	}
	close(start)
	require.ElementsMatch(t, []int{200, 409, 409, 409}, []int{<-codes, <-codes, <-codes, <-codes})
	stored, err := repo.GetDirective(ctx, "d1")
	require.NoError(t, err)
	require.Equal(t, "original", stored.Content)
	require.Equal(t, types.DirectiveStatusCompleted, stored.Status)
	events, err := repo.ListEvents(ctx, "d1")
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "completed", events[0].EventType)
}
