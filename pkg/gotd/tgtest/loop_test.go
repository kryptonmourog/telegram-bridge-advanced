package tgtest_test

import (
	"context"
	"crypto/rand"
	"io"
	"testing"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/go-faster/errors"
	"github.com/gotd/neo"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"go.mau.fi/mautrix-telegram/pkg/gotd/crypto"
	"go.mau.fi/mautrix-telegram/pkg/gotd/session"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tdsync"
	"go.mau.fi/mautrix-telegram/pkg/gotd/telegram"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tg"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tgtest/cluster"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tgtest/services"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tgtest/services/config"
)

// Сервер должен отклонять ключ больше минуты, прежде чем клиент его заменит.
// При повторном подключении переводим часы клиента без реального ожидания.
const sessionRetryDelay = time.Minute + time.Second

type sessionBackoff struct {
	clock   *neo.Time
	retries int
}

func (b *sessionBackoff) Reset() {}

func (b *sessionBackoff) NextBackOff() time.Duration {
	b.retries++
	if b.retries == 2 {
		b.clock.Travel(sessionRetryDelay)
	}
	return 0
}

func TestSessionHandle(t *testing.T) {
	test := func(storage session.Storage, t *testing.T, retry *sessionBackoff) error {
		log := zaptest.NewLogger(t)
		defer func() { _ = log.Sync() }()

		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		g := tdsync.NewCancellableGroup(ctx)
		c := cluster.NewCluster(cluster.Options{
			Logger: log.Named("cluster"),
		})
		d := c.Dispatch(2, "server").Fallback(services.NotImplemented)
		config.NewService(&tg.Config{}, &tg.CDNConfig{}).Register(d)

		g.Go(c.Up)

		g.Go(func(ctx context.Context) error {
			select {
			case <-c.Ready():
			case <-ctx.Done():
				return ctx.Err()
			}
			defer g.Cancel()

			opts := telegram.Options{
				PublicKeys:     c.Keys(),
				DC:             2,
				DCList:         c.List(),
				Resolver:       c.Resolver(),
				NoUpdates:      true,
				Logger:         log.Named("client"),
				SessionStorage: storage,
				RetryInterval:  100 * time.Millisecond,
			}
			if retry != nil {
				opts.Clock = retry.clock
				opts.ReconnectionBackoff = func() backoff.BackOff {
					return backoff.WithMaxRetries(retry, 2)
				}
			}
			client := telegram.NewClient(telegram.TestAppID, telegram.TestAppHash, opts)
			return client.Run(ctx, func(ctx context.Context) error {
				return nil
			})
		})

		if err := g.Wait(); err != nil && !errors.Is(err, context.Canceled) {
			return errors.Wrap(err, "wait")
		}
		return nil
	}

	t.Run("Empty", func(t *testing.T) {
		a := require.New(t)
		storage := session.StorageMemory{}
		a.NoError(test(&storage, t, nil))

		_, err := storage.Bytes(nil)
		a.NoError(err, "Must create new session")
	})
	t.Run("Unknown", func(t *testing.T) {
		a := require.New(t)
		loader := session.Loader{Storage: &session.StorageMemory{}}
		ctx := context.Background()

		key := crypto.Key{}
		_, err := io.ReadFull(rand.Reader, key[:])
		a.NoError(err)
		authKey := key.WithID()

		was := &session.Data{
			DC:        2,
			AuthKey:   authKey.Value[:],
			AuthKeyID: authKey.ID[:],
		}
		a.NoError(loader.Save(context.Background(), was))
		retry := &sessionBackoff{clock: neo.NewTime(time.Now().Add(-sessionRetryDelay))}
		a.NoError(test(loader.Storage, t, retry))
		a.Equal(2, retry.retries)

		data, err := loader.Load(ctx)
		a.NoError(err)
		a.NotEqual(was.AuthKeyID, data.AuthKeyID, "Must regenerate session")
	})
}
