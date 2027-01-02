//go:build acceptance || all

//testacc:tier=light
//testacc:resource=access

/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package access_test

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/require"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/test"
	"github.com/bpg/terraform-provider-proxmox/proxmox/access"
)

func TestAccAclUser(t *testing.T) {
	te := test.InitEnvironment(t)

	userID := fmt.Sprintf("testacl%s@pve", gofakeit.LetterN(8))
	te.AddTemplateVars(map[string]any{
		"UserID": userID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             nil,
		PreCheck: func() {
			err := te.AccessClient().CreateUser(context.Background(), &access.UserCreateRequestBody{
				ID:       userID,
				Password: gofakeit.Password(true, true, true, true, false, 8),
			})
			require.NoError(t, err)

			t.Cleanup(func() {
				err := te.AccessClient().DeleteUser(context.Background(), userID)
				require.NoError(t, err)
			})
		},
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`resource "proxmox_acl" "test" {
					user_id = "{{.UserID}}"
					path = "/"
					role_id = "NoAccess"
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acl.test", map[string]string{
						"path":      "/",
						"role_id":   "NoAccess",
						"user_id":   userID,
						"propagate": "true",
					}),
					test.NoResourceAttributesSet("proxmox_acl.test", []string{
						"group_id",
						"token_id",
					}),
				),
			},
			{
				ResourceName:      "proxmox_acl.test",
				ImportState:       true,
				ImportStateIdFunc: testAccACLImportStateIDFunc(),
				ImportStateVerify: true,
			},
			{
				Config: te.RenderConfig(`resource "proxmox_acl" "test" {
					user_id = "{{.UserID}}"
					path = "/"
					role_id = "PVEPoolUser"
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acl.test", map[string]string{
						"path":      "/",
						"role_id":   "PVEPoolUser",
						"user_id":   userID,
						"propagate": "true",
					}),
					test.NoResourceAttributesSet("proxmox_acl.test", []string{
						"group_id",
						"token_id",
					}),
				),
			},
		},
	})
}

func TestAccAclGroup(t *testing.T) {
	te := test.InitEnvironment(t)

	groupID := fmt.Sprintf("testaclgrp%s", gofakeit.LetterN(8))
	te.AddTemplateVars(map[string]any{
		"GroupID": groupID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             nil,
		PreCheck: func() {
			err := te.AccessClient().CreateGroup(context.Background(), &access.GroupCreateRequestBody{
				ID: groupID,
			})
			require.NoError(t, err)

			t.Cleanup(func() {
				err := te.AccessClient().DeleteGroup(context.Background(), groupID)
				require.NoError(t, err)
			})
		},
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`resource "proxmox_acl" "test" {
					group_id = "{{.GroupID}}"
					path = "/"
					role_id = "NoAccess"
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acl.test", map[string]string{
						"path":      "/",
						"role_id":   "NoAccess",
						"group_id":  groupID,
						"propagate": "true",
					}),
					test.NoResourceAttributesSet("proxmox_acl.test", []string{
						"user_id",
						"token_id",
					}),
				),
			},
			{
				ResourceName:      "proxmox_acl.test",
				ImportState:       true,
				ImportStateIdFunc: testAccACLImportStateIDFunc(),
				ImportStateVerify: true,
			},
			{
				Config: te.RenderConfig(`resource "proxmox_acl" "test" {
					group_id = "{{.GroupID}}"
					path = "/"
					role_id = "PVEPoolUser"
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acl.test", map[string]string{
						"path":      "/",
						"role_id":   "PVEPoolUser",
						"group_id":  groupID,
						"propagate": "true",
					}),
					test.NoResourceAttributesSet("proxmox_acl.test", []string{
						"user_id",
						"token_id",
					}),
				),
			},
		},
	})
}

func TestAccAclToken(t *testing.T) {
	te := test.InitEnvironment(t)

	userID := fmt.Sprintf("testacltok%s@pve", gofakeit.LetterN(8))
	tokenName := gofakeit.LetterN(8)
	tokenID := fmt.Sprintf("%s!%s", userID, tokenName)
	te.AddTemplateVars(map[string]any{
		"TokenID": tokenID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             nil,
		PreCheck: func() {
			err := te.AccessClient().CreateUser(context.Background(), &access.UserCreateRequestBody{
				ID:       userID,
				Password: gofakeit.Password(true, true, true, true, false, 8),
			})
			require.NoError(t, err)

			_, err = te.AccessClient().CreateUserToken(
				context.Background(), userID, tokenName, &access.UserTokenCreateRequestBody{},
			)
			require.NoError(t, err)

			t.Cleanup(func() {
				_ = te.AccessClient().DeleteUserToken(context.Background(), userID, tokenName)
				err := te.AccessClient().DeleteUser(context.Background(), userID)
				require.NoError(t, err)
			})
		},
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`resource "proxmox_acl" "test" {
					token_id = "{{.TokenID}}"
					path = "/"
					role_id = "NoAccess"
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acl.test", map[string]string{
						"path":      "/",
						"role_id":   "NoAccess",
						"token_id":  tokenID,
						"propagate": "true",
					}),
					test.NoResourceAttributesSet("proxmox_acl.test", []string{
						"user_id",
						"group_id",
					}),
				),
			},
			{
				ResourceName:      "proxmox_acl.test",
				ImportState:       true,
				ImportStateIdFunc: testAccACLImportStateIDFunc(),
				ImportStateVerify: true,
			},
			{
				Config: te.RenderConfig(`resource "proxmox_acl" "test" {
					token_id = "{{.TokenID}}"
					path = "/"
					role_id = "PVEPoolUser"
				}`),
				Check: resource.ComposeTestCheckFunc(
					test.ResourceAttributes("proxmox_acl.test", map[string]string{
						"path":      "/",
						"role_id":   "PVEPoolUser",
						"token_id":  tokenID,
						"propagate": "true",
					}),
					test.NoResourceAttributesSet("proxmox_acl.test", []string{
						"user_id",
						"group_id",
					}),
				),
			},
		},
	})
}

func TestAccAclPropagate(t *testing.T) {
	te := test.InitEnvironment(t)

	userID := fmt.Sprintf("testacl%s@pve", gofakeit.LetterN(8))
	te.AddTemplateVars(map[string]any{
		"UserID": userID,
	})

	config := func(propagate bool) string {
		return te.RenderConfig(fmt.Sprintf(`resource "proxmox_acl" "test" {
			user_id   = "{{.UserID}}"
			path      = "/vms"
			role_id   = "PVEAuditor"
			propagate = %t
		}`, propagate))
	}

	check := func(propagate bool) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			test.ResourceAttributes("proxmox_acl.test", map[string]string{
				"id":        regexp.QuoteMeta("/vms?" + userID + "?PVEAuditor"),
				"path":      "/vms",
				"role_id":   "PVEAuditor",
				"user_id":   userID,
				"propagate": strconv.FormatBool(propagate),
			}),
			testAccCheckACLPropagate(te, "/vms", userID, "PVEAuditor", propagate),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		PreCheck: func() {
			err := te.AccessClient().CreateUser(context.Background(), &access.UserCreateRequestBody{
				ID:       userID,
				Password: gofakeit.Password(true, true, true, true, false, 8),
			})
			require.NoError(t, err)

			t.Cleanup(func() {
				err := te.AccessClient().DeleteUser(context.Background(), userID)
				require.NoError(t, err)
			})
		},
		Steps: []resource.TestStep{
			{
				Config: config(false),
				Check:  check(false),
			},
			{
				ResourceName:      "proxmox_acl.test",
				ImportState:       true,
				ImportStateIdFunc: testAccACLImportStateIDFunc(),
				ImportStateVerify: true,
			},
			{
				Config: config(true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("proxmox_acl.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: check(true),
			},
		},
	})
}

func TestAccAclPathNotNormalized(t *testing.T) {
	te := test.InitEnvironment(t)

	userID := fmt.Sprintf("testacl%s@pve", gofakeit.LetterN(8))
	te.AddTemplateVars(map[string]any{
		"UserID": userID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		PreCheck: func() {
			err := te.AccessClient().CreateUser(context.Background(), &access.UserCreateRequestBody{
				ID:       userID,
				Password: gofakeit.Password(true, true, true, true, false, 8),
			})
			require.NoError(t, err)

			// Deleting the user also removes the ACL the failed create leaves behind.
			t.Cleanup(func() {
				err := te.AccessClient().DeleteUser(context.Background(), userID)
				require.NoError(t, err)
			})
		},
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`resource "proxmox_acl" "test" {
					user_id = "{{.UserID}}"
					path    = "/vms/"
					role_id = "PVEAuditor"
				}`),
				ExpectError: regexp.MustCompile(`(?s)Unable to Read ACL.*After Creation`),
			},
		},
	})
}

func TestAccAclExisting(t *testing.T) {
	te := test.InitEnvironment(t)

	userID := fmt.Sprintf("testacl%s@pve", gofakeit.LetterN(8))
	te.AddTemplateVars(map[string]any{
		"UserID": userID,
	})

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             nil,
		PreCheck: func() {
			ctx := context.Background()

			err := te.AccessClient().CreateUser(ctx, &access.UserCreateRequestBody{
				ID:       userID,
				Password: gofakeit.Password(true, true, true, true, false, 8),
			})
			require.NoError(t, err)

			t.Cleanup(func() {
				err := te.AccessClient().DeleteUser(context.Background(), userID)
				require.NoError(t, err)
			})

			// ACL created outside of Terraform.
			err = te.AccessClient().UpdateACL(ctx, &access.ACLUpdateRequestBody{
				Path:  "/",
				Roles: []string{"PVEAuditor"},
				Users: []string{userID},
			})
			require.NoError(t, err)
		},
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`resource "proxmox_acl" "test" {
					user_id = "{{.UserID}}"
					path    = "/"
					role_id = "PVEAuditor"
				}`),
				ExpectError: regexp.MustCompile(`(?s)Unable to Create ACL.*already\s+exists`),
			},
			{
				Config: te.RenderConfig(`resource "proxmox_acl" "test" {
					user_id = "{{.UserID}}"
					path    = "/"
					role_id = "PVEAuditor"
				}`),
				ResourceName:       "proxmox_acl.test",
				ImportState:        true,
				ImportStateId:      "/?" + userID + "?PVEAuditor",
				ImportStatePersist: true,
			},
			{
				Config: te.RenderConfig(`resource "proxmox_acl" "test" {
					user_id = "{{.UserID}}"
					path    = "/"
					role_id = "PVEAuditor"
				}`),
				Check: test.ResourceAttributes("proxmox_acl.test", map[string]string{
					"path":      "/",
					"role_id":   "PVEAuditor",
					"user_id":   userID,
					"propagate": "true",
				}),
			},
		},
	})
}

func TestAccAclValidators(t *testing.T) {
	te := test.InitEnvironment(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: te.AccProviders,
		CheckDestroy:             nil,
		Steps: []resource.TestStep{
			{
				PlanOnly: true,
				Config: `resource "proxmox_acl" "test" {
					group_id = "test"
					path = "/"
					role_id = "test"
					token_id = "test"
				}`,
				ExpectError: regexp.MustCompile(`.*Error: Invalid Attribute Combination`),
			},
			{
				PlanOnly: true,
				Config: `resource "proxmox_acl" "test" {
					path = "/"
					role_id = "test"
					token_id = "test"
					user_id = "test"
				}`,
				ExpectError: regexp.MustCompile(`.*Error: Invalid Attribute Combination`),
			},
			{
				PlanOnly: true,
				Config: `resource "proxmox_acl" "test" {
					group_id = "test"
					path = "/"
					role_id = "test"
					user_id = "test"
				}`,
				ExpectError: regexp.MustCompile(`.*Error: Invalid Attribute Combination`),
			},
			{
				PlanOnly: true,
				Config: `resource "proxmox_acl" "test" {
					group_id = "test"
					path = "/"
					role_id = "test"
					token_id = "test"
					user_id = "test"
				}`,
				ExpectError: regexp.MustCompile(`.*Error: Invalid Attribute Combination`),
			},
		},
	})
}

func testAccCheckACLPropagate(te *test.Environment, path, userID, roleID string, propagate bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		acls, err := te.AccessClient().GetACL(context.Background())
		if err != nil {
			return fmt.Errorf("failed to get ACLs: %w", err)
		}

		for _, acl := range acls {
			if acl.Path != path || acl.UserOrGroupID != userID || acl.RoleID != roleID {
				continue
			}

			if acl.Propagate == nil || bool(*acl.Propagate) != propagate {
				return fmt.Errorf("expected propagate %t for %s on %s", propagate, userID, path)
			}

			return nil
		}

		return fmt.Errorf("no ACL for %s with role %s on %s", userID, roleID, path)
	}
}

func testAccACLImportStateIDFunc() resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		resourceName := "proxmox_acl.test"

		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("not found: %s", resourceName)
		}

		path := rs.Primary.Attributes["path"]

		groupID := rs.Primary.Attributes["group_id"]
		tokenID := rs.Primary.Attributes["token_id"]
		userID := rs.Primary.Attributes["user_id"]
		entityID := groupID + tokenID + userID

		roleID := rs.Primary.Attributes["role_id"]

		return path + "?" + entityID + "?" + roleID, nil
	}
}
