package clean

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestAuthRunes(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, 0, AuthRunes(""))
		assert.Equal(t, 0, AuthRunes("  \x00<>  "))
	})
	t.Run("Dropped", func(t *testing.T) {
		assert.Equal(t, 9, AuthRunes("  Photo\x01 <Adm>  "))
		assert.Equal(t, 1, AuthRunes("< x"))
	})
	t.Run("Uncapped", func(t *testing.T) {
		assert.Equal(t, 600, AuthRunes(strings.Repeat("a", 600)))
		assert.Equal(t, AuthMaxRunes+1, AuthRunes(strings.Repeat("a", AuthMaxRunes)+"b"))
	})
	t.Run("TrailingOther", func(t *testing.T) {
		assert.Equal(t, AuthMaxRunes+1, AuthRunes(strings.Repeat("a", AuthMaxRunes)+"\u00a0"))
		assert.Equal(t, 2, AuthRunes("\xff\xfe"))
	})
	t.Run("MatchesAuth", func(t *testing.T) {
		for _, s := range []string{" Photo  Admins ", "\tA<b>c\x7fd ", "\u00a0x", strings.Repeat("\u023a", 100), strings.Repeat("a", AuthMaxRunes)} {
			assert.Equal(t, utf8.RuneCountInString(Auth(s)), AuthRunes(s), s)
		}
	})
}

func TestGroupID(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, "photo admins", GroupID(" Photo Admins "))
		assert.Equal(t, strings.Repeat("a", AuthMaxRunes), GroupID(strings.Repeat("A", AuthMaxRunes)))
		assert.Len(t, GroupID(strings.Repeat("\u023a", 170)), GroupIDMaxBytes)
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", GroupID(""))
		assert.Equal(t, "", GroupID("\x00<>"))
	})
	t.Run("TooLong", func(t *testing.T) {
		assert.Equal(t, "", GroupID(strings.Repeat("a", AuthMaxRunes+1)))
		assert.Equal(t, "", GroupID(strings.Repeat("a", 253)+"  users"))
		assert.Equal(t, "", GroupID(strings.Repeat("\u023a", 171)))
		assert.Equal(t, "", GroupID(strings.Repeat("\xff", 200)))
	})
	t.Run("Idempotent", func(t *testing.T) {
		for _, s := range []string{"Photo Admins", strings.Repeat("\u023a", 170), strings.Repeat("A", AuthMaxRunes), "\xffx"} {
			id := GroupID(s)
			assert.NotEmpty(t, id, s)
			assert.Equal(t, id, GroupID(id), s)
		}
	})
}

func TestGroupIDTooLong(t *testing.T) {
	assert.False(t, GroupIDTooLong(""))
	assert.False(t, GroupIDTooLong("\x00<>"))
	assert.False(t, GroupIDTooLong(strings.Repeat("a", AuthMaxRunes)+"   "))
	assert.True(t, GroupIDTooLong(strings.Repeat("a", AuthMaxRunes+1)))
	assert.True(t, GroupIDTooLong(strings.Repeat("\u3042", 171)))
	assert.True(t, GroupIDTooLong(strings.Repeat("\x01", 600)+"admins"))
	assert.False(t, GroupIDTooLong(strings.Repeat("\x01", 600)))
}

func TestAuth(t *testing.T) {
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "Admin", Auth("Admin "))
	})
	t.Run("At", func(t *testing.T) {
		assert.Equal(t, "Admin@foo", Auth(" Admin@foo "))
	})
	t.Run("Spaces", func(t *testing.T) {
		assert.Equal(t, "Admin foo", Auth(" Admin foo "))
	})
	t.Run("Padding", func(t *testing.T) {
		assert.Equal(t, "admin", Auth(" admin "))
	})
	t.Run("Flash", func(t *testing.T) {
		assert.Equal(t, "admin/user", Auth("admin/user"))
	})
	t.Run("Windows", func(t *testing.T) {
		assert.Equal(t, "DOMAIN\\Jens Mander", Auth("DOMAIN\\Jens Mander "))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", Auth("  "))
	})
	t.Run("ControlCharacter", func(t *testing.T) {
		assert.Equal(t, "admin!", Auth("admin!"+string(rune(1))))
	})
	t.Run("Clip", func(t *testing.T) {
		assert.Equal(t,
			"a34fd47a7ecd9967a89330a3f92cb55513d5eca79b6c4999dc910818c29d5b9925a3a04ed91a4e57a2c25cbfdab3a751bb8d7f3635092b9242d154f389d9700aa34fd47a7ecd9967a89330a3f92cb55513d5eca79b6c4999dc910818c29d5b9925a3a04ed91a4e57a2c25cbfdab3a751bb8d7f3635092b9242d154f389d9700",
			Auth("a34fd47a7ecd9967a89330a3f92cb55513d5eca79b6c4999dc910818c29d5b9925a3a04ed91a4e57a2c25cbfdab3a751bb8d7f3635092b9242d154f389d9700aa34fd47a7ecd9967a89330a3f92cb55513d5eca79b6c4999dc910818c29d5b9925a3a04ed91a4e57a2c25cbfdab3a751bb8d7f3635092b9242d154f389d9700a"))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", Auth(""))
	})
	t.Run("TeLessThanSGreaterThanT", func(t *testing.T) {
		assert.Equal(t, "Test", Auth("Te<s>t"))
	})
	t.Run("ApiKey", func(t *testing.T) {
		assert.Equal(t,
			"ab-prot-keech1aqu8quamiNaecuisuem1ahg7dieph8eitohzo7hoo7pe-Chohzu4eaA-Chohzu4ea-soh7Seic8eig9joojaeshe4Ahsu8zeibooCh9ooquaaleev3poLeev0su9jei2yeich3ahsi9quar1oqueic",
			Auth("ab-prot-keech1aqu8quamiNaecuisuem1ahg7dieph8eitohzo7hoo7pe-Chohzu4eaA-Chohzu4ea-soh7Seic8eig9joojaeshe4Ahsu8zeibooCh9ooquaaleev3poLeev0su9jei2yeich3ahsi9quar1oqueic"),
		)
	})
}

func TestHandle(t *testing.T) {
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin", Handle("Admin "))
	})
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin", Handle(" Admin@foo "))
	})
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin.foo", Handle(" Admin foo "))
	})
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin", Handle(" admin "))
	})
	t.Run("AdminUser", func(t *testing.T) {
		assert.Equal(t, "admin.user", Handle("admin/user"))
	})
	t.Run("Windows", func(t *testing.T) {
		assert.Equal(t, "jens.mander", Handle("DOMAIN\\Jens Mander "))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", Handle("  "))
	})
	t.Run("LeadingDot", func(t *testing.T) {
		for _, s := range []string{".", "..", "...", "/", "./", " . ", ".gitignore", ".Bob", "(bob)", "..@example.com", "corp\\..", "x\\.bob"} {
			assert.Equal(t, "", Handle(s), s)
		}
	})
	t.Run("InnerDots", func(t *testing.T) {
		assert.Equal(t, "jane..doe", Handle("Jane .Doe"))
		assert.Equal(t, "bob.", Handle("bob."))
	})
	t.Run("ControlCharacter", func(t *testing.T) {
		assert.Equal(t, "admin!", Handle("admin!"+string(rune(1))))
	})
}

func TestUsername(t *testing.T) {
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin", Username("Admin "))
	})
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin@foo", Username(" Admin@foo "))
	})
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin foo", Username(" Admin foo "))
	})
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin", Username(" admin "))
	})
	t.Run("AdminUser", func(t *testing.T) {
		assert.Equal(t, "adminuser", Username("admin/user"))
	})
	t.Run("Windows", func(t *testing.T) {
		assert.Equal(t, "domain\\jens mander", Username("DOMAIN\\Jens Mander "))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", Username("   "))
	})
	t.Run("ControlCharacter", func(t *testing.T) {
		assert.Equal(t, "admin!", Username("admin!"+string(rune(1))))
	})
}

func TestEmail(t *testing.T) {
	t.Run("ValidExamples", func(t *testing.T) {
		valid := []string{
			"user@example.com",
			"user+news@example.com",
			"user.name@sub-domain.example",
			"user_name@example.co.uk",
			"user@localhost",
			" User@Example.COM ",
		}

		for _, addr := range valid {
			assert.Equal(t, strings.ToLower(strings.TrimSpace(addr)), Email(addr), addr)
		}
	})
	t.Run("Invalid", func(t *testing.T) {
		invalid := []string{
			"userexample.com",
			"user@@example.com",
			"user@",
			"@example.com",
			"user example@example.com",
			"user@-example.com",
			"user@example..com",
		}

		for _, addr := range invalid {
			assert.Equal(t, "", Email(addr), addr)
		}
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", Email(""))
	})
}

func TestDomain(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		assert.Equal(t, "photoprism.app", Domain("photoprism.app"))
	})
	t.Run("Whitespace", func(t *testing.T) {
		assert.Equal(t, "photoprism.app", Domain(" photoprism.app "))
	})
	t.Run("Hostname", func(t *testing.T) {
		assert.Equal(t, "foo.example.com", Domain(" FOO.example.Com   "))
	})
	t.Run("Example", func(t *testing.T) {
		assert.Equal(t, "", Domain("example"))
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.Equal(t, "", Domain(" hello-photoprism "))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", Domain(""))
	})
	t.Run("Match", func(t *testing.T) {
		email := "john.doe@example.com"
		domain := Domain("example.com")

		_, emailDomain, _ := strings.Cut(Email(email), "@")

		assert.True(t, strings.HasSuffix("."+emailDomain, "."+domain))
		assert.False(t, strings.HasSuffix(".my-"+emailDomain, "."+domain))
		assert.True(t, strings.HasSuffix("my-"+emailDomain, domain))
	})
}

func TestRole(t *testing.T) {
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin", Role("Admin "))
	})
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin", Role(" Admin "))
	})
	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, "admin", Role(" admin "))
	})
	t.Run("AdmIn", func(t *testing.T) {
		assert.Equal(t, "admin", Role("adm}in"))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", Role(""))
	})
}

func TestFlags(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		s := ""
		assert.Equal(t, s, Attr(s))
	})
	t.Run("SlackScope", func(t *testing.T) {
		s := "admin.conversations.removeCustomRetention admin.usergroups:read"
		assert.Equal(t, s, Attr(s))
	})
	t.Run("Random", func(t *testing.T) {
		s := "  admin.conversations.removeCustomRetention   admin.usergroups:read  me:yes FOOt0-2U	6VU #$#%$ cm,Nu"
		cleaned := "6VU FOOt0-2U admin.conversations.removeCustomRetention admin.usergroups:read cmNu me"
		assert.Equal(t, cleaned, Attr(s))
	})
}

func TestPassword(t *testing.T) {
	t.Run("Alnum", func(t *testing.T) {
		assert.Equal(t, "fgdg5yw4y", Password("fgdg5yw4y "))
	})
	t.Run("Upper", func(t *testing.T) {
		assert.Equal(t, "AABDF24245vgfrg", Password(" AABDF24245vgfrg "))
	})
	t.Run("Special", func(t *testing.T) {
		assert.Equal(t, "!#$T#)$%I#J$I", Password("!#$T#)$%I#J$I"))
	})
}

func TestPasscode(t *testing.T) {
	t.Run("Alnum", func(t *testing.T) {
		assert.Equal(t, "fgdg5yw4y", Passcode("fgdg5yw4y "))
	})
	t.Run("Upper", func(t *testing.T) {
		assert.Equal(t, "aabdf24245vgfrg", Passcode(" AABDF24245vgfrg "))
	})
	t.Run("Special", func(t *testing.T) {
		assert.Equal(t, "tiji", Passcode("!#$T#)$%I#J$I"))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", Passcode(""))
	})
	t.Run("Space", func(t *testing.T) {
		assert.Equal(t, "", Passcode("    	"))
	})
}

// identities are the helpers that decide what a stored account name may contain.
var identities = map[string]func(string) string{"Username": Username, "Handle": Handle}

func TestIdentityHelpersEmitOnlyVisibleText(t *testing.T) {
	for name, sanitize := range identities {
		t.Run(name, func(t *testing.T) {
			eachRune(func(r rune) {
				for _, out := range sanitize("ab" + string(r) + "cd") {
					if endsLine(out) || drivesTerminal(out) || reordersText(out) {
						t.Fatalf("input U+%04X produced U+%04X", r, out)
					}
				}
			})
		})
	}
}

func TestIdentityHelpersRemoveEveryHiddenRune(t *testing.T) {
	// hidesText selects from the standard library's categories, so a classifier that stops
	// rejecting one is caught here instead of narrowing what the test looks at.
	for name, sanitize := range identities {
		t.Run(name, func(t *testing.T) {
			eachRune(func(r rune) {
				if !hidesText(r) {
					return
				}
				assert.NotContains(t, sanitize("ab"+string(r)+"cd"), string(r), "U+%04X survived", r)
			})
		})
	}
}

func TestIdentityHelpersNormalizeLookalikeSpaces(t *testing.T) {
	// Asserted exactly: the two helpers dispose of a space differently, and a rendering that
	// dropped the character would also satisfy NotContains.
	t.Run("EveryLookalike", func(t *testing.T) {
		eachRune(func(r rune) {
			if r == ' ' || !unicode.Is(unicode.Zs, r) {
				return
			}
			assert.Equal(t, "ab cd", Username("ab"+string(r)+"cd"), "U+%04X", r)
			assert.Equal(t, "ab.cd", Handle("ab"+string(r)+"cd"), "U+%04X", r)
		})
	})
	t.Run("OrdinarySpaceIsNotFolded", func(t *testing.T) {
		// Each helper already had a disposition for it, and the fold above must not change one.
		assert.Equal(t, "ab cd", Username("ab cd"))
		assert.Equal(t, "ab.cd", Handle("ab cd"))
	})
}

func TestIdentityHelpersKeepLetterFormingJoiners(t *testing.T) {
	// Both form letters in names people really have, so neither may be removed.
	for label, r := range map[string]rune{"ZWNJ": 0x200C, "ZWJ": 0x200D} {
		for name, sanitize := range identities {
			t.Run(name+"/"+label, func(t *testing.T) {
				assert.Contains(t, sanitize("ab"+string(r)+"cd"), string(r))
			})
		}
	}
}

func TestIdentityHelpersKeepOrdinaryNames(t *testing.T) {
	// Asserted exactly, so a helper that returned its input with something appended still fails.
	// The combining mark is deliberate: it is not printable on its own but forms a real letter.
	for name, sanitize := range identities {
		for _, s := range []string{"ünterlagen", "日本語", "δοκιμή", "صورة", "user-2019", "nguye\u0302n"} {
			t.Run(name+"/"+s, func(t *testing.T) {
				assert.Equal(t, s, sanitize(s))
			})
		}
	}
}

func TestIdentityHelpersAreIdempotent(t *testing.T) {
	// The stored name and the lookup key are both produced by these helpers, so a value that is
	// not their own fixpoint stops matching itself and fails authn.Username.
	for name, sanitize := range identities {
		t.Run(name, func(t *testing.T) {
			eachRune(func(r rune) {
				for _, in := range []string{"ab" + string(r), string(r) + "ab", "a" + string(r) + "b",
					"ab\u00a0" + string(r), string(r) + "\u00a0ab"} {
					// Asserting only on a mismatch keeps the sweep over every rune cheap.
					if out := sanitize(in); out != sanitize(out) {
						assert.Equal(t, out, sanitize(out), "U+%04X in %q", r, in)
					}
				}
			})
		})
	}
}

func FuzzGroupID(f *testing.F) {
	for _, s := range []string{"Photo Admins", " \x01<a>", strings.Repeat("\u023a", 170), strings.Repeat("a", 256), "\xff\xfe"} {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, s string) {
		id := GroupID(s)

		if id == "" {
			return
		}

		assert.Equal(t, strings.ToLower(Auth(s)), id)
		assert.Equal(t, id, GroupID(id))
		assert.LessOrEqual(t, len(id), GroupIDMaxBytes)
	})
}
