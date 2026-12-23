"""Record libpg_query's parse trees and deparses for the test corpus.

usage: gen.py PGORACLE extracted.json edge_exprs.txt edge_selects.txt OUTDIR
"""
import json, subprocess, sys
oracle, extracted, edge_e, edge_s, out = sys.argv[1:]
d = json.load(open(extracted))
def lines(p):
    return [l.rstrip('\n') for l in open(p, encoding='utf-8') if l.strip()]
exprs = list(dict.fromkeys(lines(edge_e) + d['exprs']))
selects = list(dict.fromkeys(lines(edge_s) + d['selects']))

def run(mode, text):
    p = subprocess.run([oracle, mode], input=text.encode(), capture_output=True)
    if p.returncode != 0:
        return None, p.stderr.decode().strip().removeprefix('error: ')
    return p.stdout.decode().rstrip('\n'), None

deparsed = {}
for e in exprs:
    dep, _ = run('expr', e + '\n')
    deparsed[e] = (dep or '').partition('\t')[2]
with open(out + '/exprs.jsonl', 'w', encoding='utf-8') as f:
    for e in exprs:
        tree, err = run('json', 'SELECT ' + e)
        rec = {'expr': e}
        if err:
            rec['error'] = err
        else:
            rec['tree'] = json.loads(tree)
            r = deparsed.get(e, '')
            if r.startswith('!'):
                rec['deparse_error'] = r
            else:
                rec['deparse'] = r
        f.write(json.dumps(rec, ensure_ascii=False) + '\n')
with open(out + '/selects.jsonl', 'w', encoding='utf-8') as f:
    for s in selects:
        tree, err = run('json', s)
        rec = {'sql': s}
        if err:
            rec['error'] = err
        else:
            rec['tree'] = json.loads(tree)
            dep, derr = run('deparse', s)
            if derr:
                rec['deparse_error'] = derr
            else:
                rec['deparse'] = dep
        f.write(json.dumps(rec, ensure_ascii=False) + '\n')
print(len(exprs), len(selects))
