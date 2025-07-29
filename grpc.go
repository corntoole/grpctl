package grpctl

import (
	"context"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"github.com/davecgh/go-spew/spew"
	"github.com/joshcarp/grpctl/internal/grpc"

	"github.com/spf13/cobra"

	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

func reflectFileDesc(flags []string) ([]protoreflect.FileDescriptor, error) {
	cmd := cobra.Command{
		FParseErrWhitelist: cobra.FParseErrWhitelist{
			UnknownFlags: true,
		},
	}
	err := persistentFlags(&cmd, "")
	if err != nil {
		return nil, err
	}

	if len(flags) > 0 && flags[0] == "__complete" {
		flags = flags[1:]
	}
	cmd.SetArgs(flags)
	var fds []protoreflect.FileDescriptor
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		addr, err := cmd.Flags().GetString("address")
		if err != nil {
			return err
		}
		if addr == "" {
			return nil
		}
		cfgFile, err := cmd.Flags().GetString("config")
		if err != nil {
			return err
		}
		if cfgFile == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			cfgFile = path.Join(home, ".grpctl.yaml")
			if _, err := os.Stat(cfgFile); os.IsNotExist(err) {
				err = config{}.save(cfgFile)
				if err != nil {
					return err
				}
			}
		}
		cfg, err := loadConfig(cfgFile)
		if err != nil {
			return err
		}
		desc, err := cfg.Entries[addr].decodeDescriptor()
		if err != nil {
			return err
		}
		if len(desc) != 0 {
			spb := &descriptorpb.FileDescriptorSet{}
			err = proto.Unmarshal(desc, spb)
			if err != nil {
				return err
			}
			fds, err = grpc.ConvertToProtoReflectDesc(spb)
			if err != nil {
				return err
			}
			return nil
		}
		headers, err := cmd.Flags().GetStringArray("header")
		if err != nil {
			return err
		}
		spew.Printf("before updating the cmd context with headers %v: %v\n\n", headers, cmd.Root().Context())
		kvs := []string{}
		for _, header := range headers {
			keyval := strings.Split(header, ":")
			if len(keyval) != 2 {
				return fmt.Errorf("headers need to be in form -H=Foo:Bar")
			}
			kvs = append(kvs, keyval[0], strings.TrimLeft(keyval[1], " "))
		}
		var ctx2 context.Context
		if len(kvs)%2 == 0 {
			md := metadata.Pairs(kvs...)
			ctx2 = metadata.NewOutgoingContext(cmd.Root().Context(), md)
			spew.Dump(kvs, ctx2)
			cmd.Root().SetContext(ctx2)
		}
		if ctx2 == nil {
			ctx2 = cmd.Root().Context()
		}
		spew.Printf("after updating the cmd context with headers %v: %v\n\n", kvs, ctx2)
		fdset, err := grpc.Reflect(cmd.Root().Context(), addr)
		if err != nil {
			spew.Dump("got error!!!!", err)
			mdd, _ := metadata.FromOutgoingContext(cmd.Root().Context())
			spew.Printf("from the root cmd context: %v\n", mdd.Get("authorization"))
			return err
		}
		fds, err = grpc.ConvertToProtoReflectDesc(fdset)
		if err != nil {
			return err
		}
		b, err := proto.Marshal(fdset)
		if err != nil {
			return err
		}
		if err := cfg.add(cfgFile, addr, b, time.Minute*15); err != nil {
			return err
		}
		return nil
	}

	err = cmd.Execute()
	return fds, err
}
