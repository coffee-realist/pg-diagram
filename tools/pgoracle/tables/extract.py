"""Extract expressions and view queries from SQL files (rough scanner)."""
import re, sys, json

def scan(s):
    """Yield (kind, text, start, end) tokens: str, ident, word, punct."""
    i, n = 0, len(s)
    while i < n:
        c = s[i]
        if c.isspace():
            i += 1; continue
        if s.startswith('--', i):
            j = s.find('\n', i); i = n if j < 0 else j; continue
        if s.startswith('/*', i):
            j = s.find('*/', i + 2); i = n if j < 0 else j + 2; continue
        if c == "'" or (c in 'eEbBxXnN' and i + 1 < n and s[i+1] == "'"):
            j = i + (2 if c != "'" else 1)
            while j < n:
                if s[j] == '\\' and c in 'eE': j += 2; continue
                if s[j] == "'":
                    if j + 1 < n and s[j+1] == "'": j += 2; continue
                    break
                j += 1
            yield ('str', s[i:j+1], i, j + 1); i = j + 1; continue
        if c == '"':
            j = s.find('"', i + 1)
            while j >= 0 and j + 1 < n and s[j+1] == '"': j = s.find('"', j + 2)
            j = n - 1 if j < 0 else j
            yield ('ident', s[i:j+1], i, j + 1); i = j + 1; continue
        if c == '$':
            m = re.match(r'\$([A-Za-z_]\w*)?\$', s[i:])
            if m:
                tag = m.group(0); j = s.find(tag, i + len(tag)); j = n if j < 0 else j + len(tag)
                yield ('str', s[i:j], i, j); i = j; continue
        if c.isalnum() or c == '_':
            m = re.match(r'[\w$.]+', s[i:])  # include dots in numbers/names loosely
            w = m.group(0)
            # split names on dots handled loosely; keep as word
            yield ('word', w, i, i + len(w)); i += len(w); continue
        yield ('punct', c, i, i + 1); i += 1

def statements(s):
    toks = list(scan(s)); cur = []
    for t in toks:
        cur.append(t)
        if t[1] == ';':
            yield cur; cur = []
    if cur: yield cur

STOP = {'not', 'null', 'constraint', 'check', 'primary', 'unique', 'references', 'generated', 'collate', 'default'}

def until(src, toks, k, stopwords):
    """Text from toks[k] to the stop at depth 0."""
    depth = 0; j = k
    while j < len(toks):
        w = toks[j][1].lower()
        if toks[j][0] == 'punct' and w == '(': depth += 1
        elif toks[j][0] == 'punct' and w == ')':
            if depth == 0: break
            depth -= 1
        elif depth == 0 and ((toks[j][0] == 'punct' and w in (',', ';')) or (toks[j][0] == 'word' and w in stopwords)):
            break
        j += 1
    if j == k: return None, j
    return src[toks[k][2]:toks[j-1][3]], j

def paren(src, toks, k):
    """Text inside the parenthesis that starts at toks[k]."""
    if k >= len(toks) or toks[k][1] != '(': return None
    depth = 0
    for j in range(k, len(toks)):
        if toks[j][1] == '(' and toks[j][0] == 'punct': depth += 1
        elif toks[j][1] == ')' and toks[j][0] == 'punct':
            depth -= 1
            if depth == 0: return src[toks[k+1][2]:toks[j-1][3]] if j > k + 1 else None
    return None

exprs, selects = [], []
for path in sys.argv[1:]:
    src = open(path, encoding='utf-8').read()
    for st in statements(src):
        words = [t[1].lower() for t in st]
        for k, t in enumerate(st):
            w = t[1].lower()
            if t[0] != 'word': continue
            if w == 'default' and k + 1 < len(st) and not (k > 0 and words[k-1] in ('drop',)):
                e, _ = until(src, st, k + 1, STOP)
                if e: exprs.append(e)
            elif w == 'check' or (w == 'as' and k > 0 and words[k-1] == 'always') or w == 'where' and 'index' in words[:6]:
                e = paren(src, st, k + 1)
                if e: exprs.append(e)
            elif w == 'using' and 'index' in words[:6]:
                e = paren(src, st, k + 2)
                if e:
                    # split index elements at depth-0 commas
                    sub = list(scan(e)); start = 0; depth = 0
                    for x in sub:
                        if x[1] == '(': depth += 1
                        elif x[1] == ')': depth -= 1
                        elif x[1] == ',' and depth == 0:
                            exprs.append(e[start:x[2]].strip()); start = x[3]
                    exprs.append(e[start:].strip())
        if len(words) > 2 and words[0] == 'create' and 'view' in words[:6]:
            for k, t in enumerate(st):
                if words[k] == 'as' and k + 1 < len(st) and words[k+1] in ('select', 'with', 'values', '('):
                    end = len(st) - 1 if st[-1][1] == ';' else len(st)
                    for j in range(k + 1, end):
                        if words[j] == 'with' and j + 1 < end and (words[j+1] in ('local', 'cascaded', 'check', 'no', 'data')):
                            end = j; break
                    selects.append(src[st[k+1][2]:st[end-1][3]])
                    break
seen = set()
out = {'exprs': [e for e in exprs if '\n' not in e and not (e in seen or seen.add(e))],
       'selects': list(dict.fromkeys(selects))}
json.dump(out, sys.stdout)
