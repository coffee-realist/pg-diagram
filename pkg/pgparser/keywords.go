package pgparser

import "strings"

// kwCategory is the category of a PostgreSQL keyword (src/include/parser/
// kwlist.h of PostgreSQL 17). Unreserved keywords act as plain identifiers
// everywhere this parser looks, so they are not listed: the parser matches
// them by their text where the syntax needs them.
type kwCategory uint8

const (
	kwNone     kwCategory = iota // an identifier or an unreserved keyword
	kwColName                    // may name a column or a table, not a function or a type
	kwTypeFunc                   // may name a function or a type, not a column
	kwReserved
)

var keywordCategories = func() map[string]kwCategory {
	m := map[string]kwCategory{}
	add := func(c kwCategory, words string) {
		for _, w := range strings.Fields(words) {
			m[w] = c
		}
	}
	add(kwColName, `between bigint bit boolean char character coalesce dec decimal
		exists extract float greatest grouping inout int integer interval json
		json_array json_arrayagg json_exists json_object json_objectagg json_query
		json_scalar json_serialize json_table json_value least merge_action
		national nchar none normalize nullif numeric out overlay position
		precision real row setof smallint substring time timestamp treat trim
		values varchar xmlattributes xmlconcat xmlelement xmlexists xmlforest
		xmlnamespaces xmlparse xmlpi xmlroot xmlserialize xmltable`)
	add(kwTypeFunc, `authorization binary collation concurrently cross
		current_schema freeze full ilike inner is isnull join left like natural
		notnull outer overlaps right similar tablesample verbose`)
	add(kwReserved, `all analyse analyze and any array as asc asymmetric both
		case cast check collate column constraint create current_catalog
		current_date current_role current_time current_timestamp current_user
		default deferrable desc distinct do else end except false fetch for
		foreign from grant group having in initially intersect into lateral
		leading limit localtime localtimestamp not null offset on only or order
		placing primary references returning select session_user some symmetric
		system_user table then to trailing true union unique user using variadic
		when where window with`)
	return m
}()

// unreservedKeywords complete the keyword list. Only the statement splitter
// needs them: like libpg_query's splitter it drops a statement that has no
// keyword at all.
var unreservedKeywords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`abort absent absolute access action add
		admin after aggregate also alter always asensitive assertion assignment
		at atomic attach attribute backward before begin breadth by cache call
		called cascade cascaded catalog chain characteristics checkpoint class
		close cluster columns comment comments commit committed compression
		conditional configuration conflict connection constraints content
		continue conversion copy cost csv cube current cursor cycle data database
		day deallocate declare defaults deferred definer delete delimiter
		delimiters depends depth detach dictionary disable discard document
		domain double drop each empty enable encoding encrypted enum error escape
		event exclude excluding exclusive execute explain expression extension
		external family filter finalize first following force format forward
		function functions generated global granted groups handler header hold
		hour identity if immediate immutable implicit import include including
		increment indent index indexes inherit inherits inline input insensitive
		insert instead invoker isolation keep key keys label language large last
		leakproof level listen load local location lock locked logged mapping
		match matched materialized maxvalue merge method minute minvalue mode
		month move name names nested new next nfc nfd nfkc nfkd no normalized
		nothing notify nowait nulls object of off oids old omit operator option
		options ordinality others over overriding owned owner parallel parameter
		parser partial partition passing password path plan plans policy
		preceding prepare prepared preserve prior privileges procedural procedure
		procedures program publication quote quotes range read reassign recheck
		recursive ref referencing refresh reindex relative release rename
		repeatable replace replica reset restart restrict return returns revoke
		role rollback rollup routine routines rows rule savepoint scalar schema
		schemas scroll search second security sequence sequences serializable
		server session set sets share show simple skip snapshot source sql stable
		standalone start statement statistics stdin stdout storage stored strict
		string strip subscription support sysid system tables tablespace target
		temp template temporary text ties transaction transform trigger truncate
		trusted type types uescape unbounded uncommitted unconditional
		unencrypted unknown unlisten unlogged until update vacuum valid validate
		validator value varying version view views volatile whitespace within
		without work wrapper write xml year yes zone`) {
		m[w] = true
	}
	return m
}()

// asLabelKeywords may not follow a select-list expression as a bare alias
// (without AS); all other keywords and identifiers may.
var asLabelKeywords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`array as char character create day except
		fetch filter for from grant group having hour intersect into limit minute
		month offset on order over overlaps precision returning second to union
		varying where window with within without year`) {
		m[w] = true
	}
	return m
}()

// quoteIdent quotes an identifier as PostgreSQL's quote_identifier does:
// unless it is all lower-case letters, digits and underscores, starts with a
// letter or underscore and is not a keyword other than an unreserved one.
func quoteIdent(s string) string {
	safe := s != "" && (s[0] == '_' || (s[0] >= 'a' && s[0] <= 'z'))
	for i := 0; safe && i < len(s); i++ {
		c := s[i]
		safe = c == '_' || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
	}
	if safe && keywordCategories[s] == kwNone {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
