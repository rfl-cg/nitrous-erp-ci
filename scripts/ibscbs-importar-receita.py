#!/usr/bin/env python3
"""Gera as migrations 0118–0121 (dados de referência do IBS/CBS) a partir do repositório da Receita Federal.

Fonte: github.com/ReceitaFederal/calculadora-rtc-regime-regular (licença MIT; ver THIRD_PARTY_NOTICES.md).
O banco da calculadora (SQLite) é montado em um arquivo temporário aplicando `flyway/sql` na ordem; nada do
repositório é executado. Depois cada tabela vira uma tabela global `rtc_*` do Postgres, com os mesmos ids.

Uso (rode com -I, sem importar nada do diretório de trabalho):
    python3 -I scripts/ibscbs-importar-receita.py ~/Documentos/referencias/ReceitaFederal/calculadora-rtc-regime-regular api/migrations

Regravar as migrations só faz sentido enquanto elas não foram aplicadas em outro ambiente. Para atualizar a base
depois, gere uma migration nova (o script aceita --primeira N para numerar a partir de outro número).
"""
import argparse
import glob
import os
import re
import sqlite3
import subprocess
import sys
import tempfile

# (arquivo, tabela SQLite, tabela Postgres). A ordem dentro de cada arquivo respeita as chaves estrangeiras.
ARQUIVOS = [
    ("regras_base", [
        ("TRIBUTO", "rtc_tributo"),
        ("SITUACAO_TRIBUTARIA", "rtc_situacao_tributaria"),
        ("TOMADOR_ESPECIFICO", "rtc_tomador_especifico"),
        ("TRATAMENTO_TRIBUTARIO", "rtc_tratamento_tributario"),
        ("CLASSIFICACAO_TRIBUTARIA", "rtc_classificacao_tributaria"),
        ("TRATAMENTO_CLASSIFICACAO", "rtc_tratamento_classificacao"),
        ("PERCENTUAL_REDUCAO", "rtc_percentual_reducao"),
        ("TRIBUTO_SITUACAO_TRIBUTARIA", "rtc_tributo_situacao"),
    ]),
    ("vinculos", [
        ("FUNDAMENTACAO_LEGAL", "rtc_fundamentacao_legal"),
        ("FUNDAMENTACAO_CLASSIFICACAO", "rtc_fundamentacao_classificacao"),
        ("ANEXO", "rtc_anexo"),
        ("NCM", "rtc_ncm"),
        ("NCM_APLICAVEL", "rtc_ncm_aplicavel"),
        ("EXCECAO_NCM_APLICAVEL", "rtc_excecao_ncm_aplicavel"),
        ("NBS", "rtc_nbs"),
        ("NBS_APLICAVEL", "rtc_nbs_aplicavel"),
        ("EXCECAO_NBS_APLICAVEL", "rtc_excecao_nbs_aplicavel"),
        ("GRUPO_DFE", "rtc_grupo_dfe"),
        ("TIPO_DFE", "rtc_tipo_dfe"),
        ("TIPO_DFE_CLASSIFICACAO", "rtc_tipo_dfe_classificacao"),
    ]),
    ("aliquotas", [
        ("UF", "rtc_uf"),
        ("ALIQUOTA_REFERENCIA", "rtc_aliquota_referencia"),
        ("ALIQUOTA_PADRAO", "rtc_aliquota_padrao"),
        ("ALIQUOTA_AD_VALOREM", "rtc_aliquota_ad_valorem"),
        ("ALIQUOTA_AD_VALOREM_PRODUTO", "rtc_aliquota_ad_valorem_produto"),
        ("ALIQUOTA_AD_VALOREM_SERVICO", "rtc_aliquota_ad_valorem_servico"),
        ("EXCECAO_AD_VALOREM_PRODUTO", "rtc_excecao_ad_valorem_produto"),
        ("EXCECAO_AD_VALOREM_SERVICO", "rtc_excecao_ad_valorem_servico"),
        # Imposto Seletivo ad rem (existeIncidenciaImpostoSeletivo da Receita olha também estas tabelas)
        ("UNIDADE_MEDIDA", "rtc_unidade_medida"),
        ("ALIQUOTA_AD_REM", "rtc_aliquota_ad_rem"),
        ("ALIQUOTA_AD_REM_PRODUTO", "rtc_aliquota_ad_rem_produto"),
        ("ALIQUOTA_AD_REM_SERVICO", "rtc_aliquota_ad_rem_servico"),
        ("EXCECAO_AD_REM_PRODUTO", "rtc_excecao_ad_rem_produto"),
        ("EXCECAO_AD_REM_SERVICO", "rtc_excecao_ad_rem_servico"),
        ("LISTA_SERVICOS_LC_116", "rtc_lista_servicos_lc116"),
        ("INDICADOR_OPERACAO_IBS_CBS", "rtc_indicador_operacao"),
        ("CLASSIF_NBS_INDOP_LC", "rtc_classif_nbs_indop_lc"),
    ]),
    ("simples_nacional", [
        ("REGIME_APURACAO_SIMPLES_NACIONAL", "rtc_sn_regime_apuracao"),
        ("ENQUADRAMENTO_REGIME_SIMPLES_NACIONAL", "rtc_sn_enquadramento"),
        ("TIPO_RECEITA_BRUTA_SIMPLES_NACIONAL", "rtc_sn_tipo_receita_bruta"),
        ("ATIVIDADE_SIMPLES_NACIONAL", "rtc_sn_atividade"),
        ("TIPO_DFE_ATIVIDADE_SIMPLES_NACIONAL", "rtc_sn_tipo_dfe_atividade"),
        ("TIPO_DFE_CALCULO_SIMPLES_NACIONAL", "rtc_sn_tipo_dfe_calculo"),
        ("SITUACAO_ISS_PAR_ALIQUOTA_SIMPLES_NACIONAL", "rtc_sn_situacao_iss"),
        ("TRANSICAO_ALIQUOTA_COMPRA_GOV_SIMPLES_NACIONAL", "rtc_sn_transicao_compra_gov"),
    ]),
]

# Prefixos de coluna de outras tabelas (para chaves estrangeiras): nome longo.
PREFIXOS = {
    "CLTR": "classificacao", "TBTO": "tributo", "SITR": "situacao", "TRTR": "tratamento", "FDLG": "fundamentacao",
    "ANXO": "anexo", "NCMA": "ncm_aplicavel", "NBSA": "nbs_aplicavel", "AADV": "aliquota_ad_valorem", "AAVP": "aliquota_ad_valorem_produto",
    "AAVS": "aliquota_ad_valorem_servico", "AARE": "aliquota_ad_rem", "AARP": "aliquota_ad_rem_produto", "AARS": "aliquota_ad_rem_servico", "UNMD": "unidade_medida", "ALRE": "aliquota_referencia", "IOIC": "indicador_operacao", "LSLC": "lista_servico",
    "TMES": "tomador_especifico", "RASN": "regime_apuracao", "ATSN": "atividade", "TPDF": "tipo_dfe", "GRDF": "grupo_dfe",
    "UF": "uf", "MUNI": "municipio", "NCM": "ncm", "NBS": "nbs", "TRBS": "tipo_receita_bruta",
}
# Colunas cujo nome curto vira outro nome (tabela SQLite, coluna) -> nome.
NOMES = {
    ("SITUACAO_TRIBUTARIA", "SITR_CD"): "cst",
    ("CLASSIFICACAO_TRIBUTARIA", "CLTR_CD"): "codigo",
    ("INDICADOR_OPERACAO_IBS_CBS", "IOIC_CD"): "codigo",
    ("NBS", "NBS_CD"): "codigo",
    ("NCM", "NCM_CD"): "codigo",
    ("UF", "UF_CD"): "codigo",
    ("UF", "UF_SIGLA"): "sigla",
    ("LISTA_SERVICOS_LC_116", "LSLC_CD"): "codigo",
    ("TIPO_DFE", "TPDF_TIPO"): "modelo",
    ("ATIVIDADE_SIMPLES_NACIONAL", "ATSN_CATIVSN"): "c_ativ_sn",
    ("TIPO_RECEITA_BRUTA_SIMPLES_NACIONAL", "TRBS_CD"): "tp_rbsn",
    ("REGIME_APURACAO_SIMPLES_NACIONAL", "RASN_CD"): "codigo",
}


def montar_banco(repo: str, destino: str) -> str:
    """Aplica flyway/sql (como o Flyway faz: cada V* em uma transação) e devolve o número da última migration."""
    db = sqlite3.connect(destino)
    arqs = sorted(glob.glob(repo + "/flyway/sql/criacao/B*.sql")) + sorted(glob.glob(repo + "/flyway/sql/manutencao/V*.sql"))
    ultima = ""
    for a in arqs:
        t = open(a, encoding="utf-8").read()
        if os.path.basename(a).startswith("V"):
            db.execute("PRAGMA foreign_keys=OFF")
            t = "BEGIN;\n" + t + "\nCOMMIT;"
            ultima = os.path.basename(a).split("__")[0]
        db.executescript(t)
    db.commit()
    db.execute("PRAGMA foreign_keys=ON")
    if db.execute("PRAGMA foreign_key_check").fetchall():
        sys.exit("a base montada tem violações de chave estrangeira")
    db.close()
    return ultima


def nome_coluna(tab: str, col: str, proprio: str) -> str:
    if (tab, col) in NOMES:
        return NOMES[(tab, col)]
    n = col[len(proprio) + 1:] if col.startswith(proprio + "_") else col
    ini = n.split("_", 1)
    if len(ini) == 2 and ini[0] in PREFIXOS:
        n = PREFIXOS[ini[0]] + "_" + ini[1].lower()
        n = n.replace("_cd", "_codigo")
    else:
        n = n.lower()
    for tira in ("in_", "b_"):
        if n.startswith(tira) and len(n) > 3:
            n = n[len(tira):]
    return n


def tipo_pg(decl: str, col: str, amostra) -> str:
    d = (decl or "").upper()
    if "VIGENCIA" in col or col.endswith("DATA_ATUALIZACAO"):
        return "date"
    if d == "BOOLEAN" or re.search(r"_(IN|IND|B)_", col):
        return "boolean"
    if d == "INTEGER":
        return "integer"
    if d == "REAL":
        return "numeric"
    if d == "TEXT":
        return "text"
    vals = [v for v in amostra if v is not None]  # sem tipo declarado: infere pelos dados
    if vals and all(isinstance(v, int) for v in vals):
        return "integer"
    if vals and all(isinstance(v, (int, float)) for v in vals):
        return "numeric"
    return "text"


def literal(v, tipo: str) -> str:
    if v is None:
        return "NULL"
    if tipo == "boolean":
        return "true" if v else "false"
    if tipo == "integer":
        return str(int(v))
    if tipo == "numeric":
        f = float(v)
        return str(int(f)) if f.is_integer() and abs(f) < 1e15 else repr(f)
    s = str(v)
    if "\\" in s or "\n" in s or "\r" in s:
        return "E'" + s.replace("\\", "\\\\").replace("'", "''").replace("\r\n", "\\n").replace("\n", "\\n").replace("\r", "\\n") + "'"
    return "'" + s.replace("'", "''") + "'"


def gerar_tabela(db, tab: str, pg: str, importadas: dict):
    info = db.execute(f"PRAGMA table_info({tab})").fetchall()  # cid,name,type,notnull,dflt,pk
    proprio = info[0][1].split("_", 1)[0]
    linhas = db.execute(f"SELECT * FROM {tab}").fetchall()
    cols, tipos, nomes = [], [], []
    for i, (_, c, decl, notnull, _, pk) in enumerate(info):
        amostra = [r[i] for r in linhas[:200]]
        t = tipo_pg(decl, c, amostra)
        cols.append(c)
        tipos.append(t)
        nomes.append(nome_coluna(tab, c, proprio))
    fks = {}
    for f in db.execute(f"PRAGMA foreign_key_list({tab})").fetchall():
        if f[2] in importadas:
            fks[f[3]] = (importadas[f[2]], f[4])
    pks = [c for (_, c, _, _, _, pk) in sorted(info, key=lambda x: x[5]) if pk]
    defs = []
    for (_, c, decl, notnull, _, pk), n, t in zip(info, nomes, tipos):
        d = f"  {n} {t}"
        if notnull or pk:
            d += " NOT NULL"
        defs.append(d)
    pk_nomes = [nomes[cols.index(c)] for c in pks]
    defs.append(f"  PRIMARY KEY ({', '.join(pk_nomes)})")
    idx = []
    for c, (alvo_pg, alvo_col) in fks.items():
        n = nomes[cols.index(c)]
        alvo_nome = importadas_cols[alvo_pg][alvo_col]
        defs.append(f"  FOREIGN KEY ({n}) REFERENCES {alvo_pg}({alvo_nome})")
        idx.append(f"CREATE INDEX {pg}_{n}_idx ON {pg} ({n});")
    sql = [f"CREATE TABLE {pg} (", ",\n".join(defs), ");"]
    sql = ["\n".join(sql[:1] + [sql[1]] + sql[2:])] + idx
    ins = []
    for k in range(0, len(linhas), 400):
        bloco = linhas[k:k + 400]
        vals = ",\n".join("(" + ", ".join(literal(v, t) for v, t in zip(r, tipos)) + ")" for r in bloco)
        ins.append(f"INSERT INTO {pg} ({', '.join(nomes)}) VALUES\n{vals};")
    return sql, ins, len(linhas), nomes, cols


importadas_cols = {}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("repo")
    ap.add_argument("saida")
    ap.add_argument("--primeira", type=int, default=118)
    a = ap.parse_args()
    repo = os.path.expanduser(a.repo)
    with tempfile.TemporaryDirectory() as tmp:
        banco = os.path.join(tmp, "rtc.db")
        ultima = montar_banco(repo, banco)
        db = sqlite3.connect(banco)
        commit = subprocess.run(["git", "-C", repo, "rev-parse", "--short", "HEAD"], capture_output=True, text=True).stdout.strip()
        cl = open(repo + "/CHANGELOG.md", encoding="utf-8").read()
        m = re.search(r"## \[([\d.]+)\] - (\d{4}-\d{2}-\d{2})", cl)
        versao, data = (m.group(1), m.group(2)) if m else ("?", "?")
        importadas = {}
        for _, tabelas in ARQUIVOS:
            for tab, pg in tabelas:
                importadas[tab] = pg
        # primeiro passo: nomes das colunas de cada tabela (para as chaves estrangeiras)
        for tab, pg in importadas.items():
            info = db.execute(f"PRAGMA table_info({tab})").fetchall()
            proprio = info[0][1].split("_", 1)[0]
            importadas_cols[pg] = {c[1]: nome_coluna(tab, c[1], proprio) for c in info}
        os.makedirs(a.saida, exist_ok=True)
        numero = a.primeira
        for nome, tabelas in ARQUIVOS:
            ups, inserts, downs, resumo = [], [], [], []
            for tab, pg in tabelas:
                sql, ins, n, _, _ = gerar_tabela(db, tab, pg, importadas)
                ups += sql
                inserts += ins
                downs.append(f"DROP TABLE {pg};")
                resumo.append(f"{pg} ({n})")
            cab = [
                "-- +goose Up",
                f"-- X-12 · dados de referência do IBS/CBS ({nome.replace('_', ' ')}), importados da calculadora da Receita Federal",
                f"-- (calculadora-rtc-regime-regular {versao} de {data}, commit {commit}, base até a migration {ultima} do Flyway; licença MIT, ver THIRD_PARTY_NOTICES.md).",
                "-- Gerado por scripts/ibscbs-importar-receita.py; não edite à mão. Tabelas globais (sem tenant_id), SOMENTE LEITURA para o papel da aplicação.",
                "-- Tabelas: " + ", ".join(resumo) + ".",
            ]
            if numero == a.primeira:
                cab += [
                    "CREATE TABLE rtc_versao_base (",
                    "  fonte text NOT NULL PRIMARY KEY, versao text NOT NULL, commit_ref text NOT NULL, data_versao text NOT NULL, ultima_migration text NOT NULL,",
                    "  descricao text NOT NULL DEFAULT ''",
                    ");",
                    f"INSERT INTO rtc_versao_base (fonte, versao, commit_ref, data_versao, ultima_migration, descricao) VALUES ('calculadora-rtc-regime-regular', '{versao}', '{commit}', '{data}', '{ultima}', 'Base de dados abertos (CST, cClassTrib, tratamentos, alíquotas, NBS, Simples Nacional)');",
                ]
                downs.append("DROP TABLE rtc_versao_base;")
            corpo = cab + ups + inserts
            # o papel da aplicação só lê: tira o que o ALTER DEFAULT PRIVILEGES da 0003 concede
            nomes_pg = ([ "rtc_versao_base" ] if numero == a.primeira else []) + [pg for _, pg in tabelas]
            corpo += [
                "-- +goose StatementBegin",
                "DO $$",
                "BEGIN",
                "  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN",
                f"    REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON {', '.join(nomes_pg)} FROM nitrous_app;",
                "  END IF;",
                "END $$;",
                "-- +goose StatementEnd",
                "",
                "-- +goose Down",
            ] + list(reversed(downs))
            arq = os.path.join(a.saida, f"{numero:04d}_rtc_{nome}.sql")
            open(arq, "w", encoding="utf-8", newline="\n").write("\n".join(corpo) + "\n")
            print(arq, os.path.getsize(arq) // 1024, "KB;", ", ".join(resumo))
            numero += 1


if __name__ == "__main__":
    main()
