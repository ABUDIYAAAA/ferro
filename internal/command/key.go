package command

import (
	"context"
	"strings"
	"time"

	"github.com/ABUDIYAAAA/ferro/internal/resp"
	"github.com/ABUDIYAAAA/ferro/internal/store"
)

// DelSpec returns the command Spec for DEL <key> [key ...].
func DelSpec(st *store.Store) Spec {
	return Spec{
		Name:    Del,
		MinArgs: 1,
		MaxArgs: UnlimitedArgs,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			var deleted int64
			for _, key := range cmd.Args {
				if st.Del(key) {
					deleted++
				}
			}
			return resp.Integer(deleted)
		},
	}
}

// TTLSpec returns the command Spec for TTL <key>.
func TTLSpec(st *store.Store) Spec {
	return Spec{
		Name:    TTL,
		MinArgs: 1,
		MaxArgs: 1,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			return resp.Integer(st.TTL(cmd.Args[0]))
		},
	}
}

// ExpireSpec returns the command Spec for EXPIRE <key> <seconds> [NX | XX | GT | LT].
func ExpireSpec(st *store.Store) Spec {
	return Spec{
		Name:    Expire,
		MinArgs: 2,
		MaxArgs: 3,
		Handler: func(_ context.Context, cmd Cmd) resp.Value {
			sec, err := cmd.Args.Int64(1)
			if err != nil {
				return resp.Error(ErrInvalidArg.Error())
			}

			var flag string
			if cmd.Args.Len() == 3 {
				flag = strings.ToUpper(cmd.Args[2])
				if flag != "NX" && flag != "XX" && flag != "GT" && flag != "LT" {
					return resp.Error(ErrSyntax.Error())
				}
			}

			key := cmd.Args[0]
			curExp, ok := st.ExpiresAt(key)
			if !ok {
				return resp.Integer(0)
			}

			newExp := time.Now().Add(time.Duration(sec) * time.Second).UnixNano()

			switch flag {
			case "NX":
				if curExp != 0 {
					return resp.Integer(0)
				}
			case "XX":
				if curExp == 0 {
					return resp.Integer(0)
				}
			case "GT":
				if curExp == 0 || newExp <= curExp {
					return resp.Integer(0)
				}
			case "LT":
				if curExp != 0 && newExp >= curExp {
					return resp.Integer(0)
				}
			}

			if sec <= 0 {
				st.Del(key)
				return resp.Integer(1)
			}

			st.SetExpireAt(key, newExp)
			return resp.Integer(1)
		},
	}
}
