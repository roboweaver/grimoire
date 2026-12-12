package storagetest

import (
	"os"
	"testing"

	"github.com/roboweaver/grimoire/internal/storage"
)

func TestMySQLContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunContract(t, func(t *testing.T) (*storage.Repositories, func()) {
		return newReposFromDSN(t, "mysql", dsn)
	})
}

func TestMySQLTermParentContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunTermParentContract(t, func(t *testing.T) (*storage.Repositories, func()) {
		return newReposFromDSN(t, "mysql", dsn, SeedNestedCategories)
	})
}

func TestMySQLArchiveContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunArchiveContract(t, func(t *testing.T) (*storage.Repositories, func()) {
		return newReposFromDSN(t, "mysql", dsn, SeedArchiveFixtures)
	})
}

func TestMySQLNicenameContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunNicenameContract(t, func(t *testing.T) (*storage.Repositories, func()) {
		return newReposFromDSN(t, "mysql", dsn, SeedDuplicateNicenames)
	})
}

func TestMySQLNicenameAuditorContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunNicenameAuditorContract(t,
		func(t *testing.T) (*storage.Repositories, func()) {
			return newReposFromDSN(t, "mysql", dsn, SeedDuplicateNicenames)
		},
		func(t *testing.T) (*storage.Repositories, func()) {
			return newReposFromDSN(t, "mysql", dsn)
		})
}

func TestMySQLMediaWriteMetaContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunMediaWriteMetaContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLPostDependentsPurgerContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunPostDependentsPurgerContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLPostMenuItemPurgerContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunPostMenuItemPurgerContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLNavMenuDeleteItemContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunNavMenuDeleteItemContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLPostTermRelationshipPurgerContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunPostTermRelationshipPurgerContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLMediaDeleteContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunMediaDeleteContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLTermCountContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunTermCountContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLPostTrasherContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunPostTrasherContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLNavMenuTrashedTargetContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunNavMenuTrashedTargetContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLTrashedPostListerContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunTrashedPostListerContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLPostMetaBackupSizesContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunPostMetaBackupSizesContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLPostMetaThumbSharedContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunPostMetaThumbSharedContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLThemeModCleanerContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunThemeModCleanerContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLPostSearchContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunPostSearchContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLCommentEditorContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunCommentEditorContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}

func TestMySQLRevisionBrowserContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunRevisionBrowserContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}
func TestMySQLPageTemplateContract(t *testing.T) {
	dsn := os.Getenv("GRIMOIRE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GRIMOIRE_TEST_MYSQL_DSN to run the MySQL contract suite")
	}
	RunPageTemplateContract(t, func(t *testing.T) (*storage.Repositories, string, string, func()) {
		repos, prefix, cleanup := newReposFromDSNWithPrefix(t, "mysql", dsn)
		return repos, "mysql", prefix, cleanup
	})
}
