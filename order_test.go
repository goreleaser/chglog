package chglog

import (
	"fmt"
	"log"
	"os"
	"testing"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
	"github.com/smartystreets/goconvey/convey"
)

type testRepo struct {
	Git    *git.Repository
	Source *git.Worktree
	seqno  int
}

func newTestRepo() *testRepo {
	var (
		repo *git.Repository
		tree *git.Worktree
		err  error
	)

	fs := memfs.New()

	if repo, err = git.Init(memory.NewStorage(), fs); err != nil {
		log.Fatal(err)
	}

	if tree, err = repo.Worktree(); err != nil {
		log.Fatal(err)
	}

	return &testRepo{
		Git:    repo,
		Source: tree,
	}
}

// modifyAndCommit creates the file if it does not exist, appends a
// change, commits the file, and returns the hash of the commit.
func (r *testRepo) modifyAndCommit(opts *git.CommitOptions) plumbing.Hash {
	filename := "file"
	var (
		hash plumbing.Hash
		err  error
		file billy.File
	)

	if file, err = r.Source.Filesystem.OpenFile(filename, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o666); err != nil {
		log.Fatal(err)
	}

	if _, err = fmt.Fprintf(file, "commit %d\n", r.seqno); err != nil {
		log.Fatal(err)
	}
	_ = file.Close()

	if _, err = r.Source.Add(filename); err != nil {
		log.Fatal(err)
	}

	if hash, err = r.Source.Commit(fmt.Sprintf("commit %d", r.seqno), opts); err != nil {
		log.Fatal(err)
	}

	r.seqno++

	return hash
}

func defSignature() *object.Signature {
	tm, err := time.Parse(time.RFC3339, "2000-01-01T12:00:00+07:00")
	if err != nil {
		tm = time.Now()
	}

	return &object.Signature{
		Name:  "John Doe",
		Email: "John.Doe@example.com",
		When:  tm,
	}
}

func defCommitOptions() *git.CommitOptions {
	return &git.CommitOptions{
		Author:    defSignature(),
		Committer: defSignature(),
	}
}

func TestOrderChangelog(t *testing.T) {
	goldCLE, err := Parse("./testdata/gold-order-changelog.yml")
	if err != nil {
		t.Fatal(err)
	}

	repo := newTestRepo()

	for i := 0; i <= 10; i++ {
		hash := repo.modifyAndCommit(defCommitOptions())

		if _, err = repo.Git.CreateTag(fmt.Sprintf("v0.%d.0", i), hash, nil); err != nil {
			t.Fatal(err)
		}
	}

	testCLE, err := InitChangelog(repo.Git, "", nil, nil, false, false)
	if err != nil {
		t.Fatal(err)
	}

	convey.Convey("Generated entry should be the same as the golden entry", t, func() {
		convey.So(testCLE, convey.ShouldResemble, goldCLE)
	})
}

func TestOffBranchTags(t *testing.T) {
	cle, err := Parse("./testdata/gold-order-changelog.yml")
	if err != nil {
		t.Fatal(err)
	}

	// remove odd entries

	goldCLE := make(ChangeLogEntries, len(cle)/2+1)
	for i := range cle {
		if i%2 == 0 {
			goldCLE[i/2] = cle[i]
		}
	}

	repo := newTestRepo()
	tree, err := repo.Git.Worktree()
	if err != nil {
		t.Fatal(err)
	}

	// initial commit on master

	hash := repo.modifyAndCommit(defCommitOptions())
	if _, err = repo.Git.CreateTag("v0.0.0", hash, nil); err != nil {
		t.Fatal(err)
	}

	// second commit on develop

	err = tree.Checkout(&git.CheckoutOptions{
		Branch: plumbing.NewBranchReferenceName("develop"),
		Create: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	hash = repo.modifyAndCommit(defCommitOptions())
	if _, err = repo.Git.CreateTag("v0.1.0", hash, nil); err != nil {
		t.Fatal(err)
	}

	// alternate branches for commits

	master := plumbing.NewBranchReferenceName("master")
	develop := plumbing.NewBranchReferenceName("develop")

	for i := 2; i <= 10; i++ {
		branch := master
		if i%2 != 0 {
			branch = develop
		}

		t.Logf("%v branch=%v\n", i, branch)

		err = tree.Checkout(&git.CheckoutOptions{Branch: branch})
		if err != nil {
			t.Fatal(err)
		}

		hash := repo.modifyAndCommit(defCommitOptions())

		if _, err = repo.Git.CreateTag(fmt.Sprintf("v0.%d.0", i), hash, nil); err != nil {
			t.Fatal(err)
		}
	}

	testCLE, err := InitChangelog(repo.Git, "", nil, nil, false, false)
	if err != nil {
		t.Fatal(err)
	}

	// zero all commit hashes (don't care about these)

	for i := range testCLE {
		for j := range testCLE[i].Changes {
			testCLE[i].Changes[j].Commit = ""
		}
	}
	for i := range goldCLE {
		for j := range goldCLE[i].Changes {
			goldCLE[i].Changes[j].Commit = ""
		}
	}

	convey.Convey("Generated entry should be the same as the golden entry", t, func() {
		convey.So(testCLE, convey.ShouldResemble, goldCLE)
	})
}

func TestSemverTag(t *testing.T) {
	repo := newTestRepo()
	tag := "1.0.0"

	convey.Convey("Semver tags should be parsed", t, func() {
		hash := repo.modifyAndCommit(defCommitOptions())

		if _, err := repo.Git.CreateTag(tag, hash, nil); err != nil {
			t.Fatal(err)
		}

		cle, err := InitChangelog(repo.Git, "", nil, nil, false, false)
		if err != nil {
			t.Fatal(err)
		}

		convey.So(cle, convey.ShouldHaveLength, 1)
		convey.So(cle[0].Semver, convey.ShouldEqual, tag)
	})

	convey.Convey("Not Semver tags should be ignored", t, func() {
		hash := repo.modifyAndCommit(defCommitOptions())

		if _, err := repo.Git.CreateTag("text", hash, nil); err != nil {
			t.Fatal(err)
		}

		cle, err := InitChangelog(repo.Git, "", nil, nil, false, false)
		if err != nil {
			t.Fatal(err)
		}

		convey.So(cle, convey.ShouldHaveLength, 1)
		convey.So(cle[0].Semver, convey.ShouldEqual, tag)
	})
}

func TestPickVersion(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want string
	}{
		{"release vs same-core prerelease", "v1.0.0", "v1.0.0-rc.1", "v1.0.0"},
		{"release vs later patch prerelease", "v1.0.0", "v1.0.1-rc.1", "v1.0.0"},
		{"release vs later minor prerelease", "v1.0.0", "v1.1.0-rc.1", "v1.0.0"},
		{"release vs later major prerelease", "v1.0.0", "v2.0.0-rc.1", "v1.0.0"},
		{"older release vs newer prerelease", "v1.0.0", "v3.0.0-beta", "v1.0.0"},
		{"two prereleases pick highest", "v1.0.0-rc.1", "v1.0.0-rc.2", "v1.0.0-rc.2"},
		{"prerelease only stays prerelease", "v1.0.0-rc.1", "v1.0.1-rc.1", "v1.0.1-rc.1"},
		// One entry per commit: the highest stable version is the one kept.
		{"multiple stable picks highest", "v1.0.0", "v1.1.0", "v1.1.0"},
		{"multiple stable picks highest major", "v1.1.0", "v2.0.0", "v2.0.0"},
		// Equal precedence: build metadata is not ordered by semver, so the
		// raw tag string is used as a deterministic tie-break.
		{"build metadata tie-break", "v1.0.0+bbb", "v1.0.0+aaa", "v1.0.0+aaa"},
	}

	for _, tc := range cases {
		a, b := semver.MustParse(tc.a), semver.MustParse(tc.b)
		if got := pickVersion(a, b); got.Original() != tc.want {
			t.Errorf("%s: pickVersion(%s, %s) = %s, want %s", tc.name, tc.a, tc.b, got.Original(), tc.want)
		}

		if got := pickVersion(b, a); got.Original() != tc.want {
			t.Errorf("%s: pickVersion(%s, %s) = %s, want %s", tc.name, tc.b, tc.a, got.Original(), tc.want)
		}
	}

	if got := pickVersion(nil, semver.MustParse("v1.0.0")); got.Original() != "v1.0.0" {
		t.Errorf("pickVersion(nil, v1.0.0) = %s", got.Original())
	}
}

// TestSameCommitTagSelection runs InitChangelog end to end. Tag iteration
// order is a map range in the in-memory store, so the exact order is not
// controlled here; TestPickVersion covers both argument orders
// deterministically. Every case below fails on a precedence-only rule.
func TestSameCommitTagSelection(t *testing.T) {
	cases := []struct {
		name      string
		tags      []string
		annotated bool
		want      []string
	}{
		{"same-core prerelease", []string{"v1.0.0", "v1.0.0-rc.1"}, false, []string{"1.0.0"}},
		{"later patch prerelease", []string{"v1.0.0", "v1.0.1-rc.1"}, false, []string{"1.0.0"}},
		{"later minor prerelease", []string{"v1.0.0", "v1.1.0-rc.1"}, true, []string{"1.0.0"}},
		{"later major prerelease", []string{"v1.0.0", "v2.0.0-rc.1"}, false, []string{"1.0.0"}},
		{"later major prerelease annotated", []string{"v1.0.0", "v2.0.0-rc.1"}, true, []string{"1.0.0"}},
		{"multiple stable keeps highest", []string{"v1.0.0", "v1.1.0", "v2.0.0"}, false, []string{"2.0.0"}},
		{"prerelease only gives no entry", []string{"v1.0.0-rc.1", "v1.0.0-rc.2"}, false, []string{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newTestRepo()
			hash := repo.modifyAndCommit(defCommitOptions())

			for i, tag := range tc.tags {
				var opts *git.CreateTagOptions
				// Mix annotated and lightweight tags on the same commit.
				if tc.annotated && i%2 == 0 {
					opts = &git.CreateTagOptions{Tagger: defSignature(), Message: tag}
				}

				if _, err := repo.Git.CreateTag(tag, hash, opts); err != nil {
					t.Fatal(err)
				}
			}

			cle, err := InitChangelog(repo.Git, "", nil, nil, false, false)
			if err != nil {
				t.Fatal(err)
			}

			got := make([]string, 0, len(cle))
			for _, e := range cle {
				got = append(got, e.Semver)
			}

			if len(got) != len(tc.want) || (len(got) == 1 && got[0] != tc.want[0]) {
				t.Errorf("got entries %v, want %v", got, tc.want)
			}
		})
	}
}
