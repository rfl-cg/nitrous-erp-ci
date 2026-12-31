#!/usr/bin/env python3
"""Gera as tabelas oficiais embutidas em api/internal/fiscal/tabelas/dados (CFOP e CEST) a partir dos arquivos baixados.

Uso: python3 -I scripts/gerar-tabelas-fiscais.py <Tabela CFOP do Portal .xlsx> <CV142_18.html> <data da consulta AAAA-MM-DD>

Fontes (baixe de novo antes de regerar; o cabeçalho de cada .tsv guarda versão, data e SHA-256):
- CFOP: Portal Nacional da NF-e, «Tabela de CFOP» (IT 2023.002), em https://www.nfe.fazenda.gov.br/portal/listaConteudo.aspx?tipoConteudo=/NJarYc9nus=
- CEST: Convênio ICMS 142/18 (texto consolidado do CONFAZ), https://www.confaz.fazenda.gov.br/legislacao/convenios/2018/CV142_18
"""
import hashlib
import html
import os
import re
import sys
import zipfile
import xml.etree.ElementTree as ET

NS = '{http://schemas.openxmlformats.org/spreadsheetml/2006/main}'
DESTINO = os.path.join(os.path.dirname(os.path.abspath(sys.argv[0])), '..', 'api', 'internal', 'fiscal', 'tabelas', 'dados')


def sha(caminho):
    return hashlib.sha256(open(caminho, 'rb').read()).hexdigest()


def um_espaco(texto):
    return re.sub(r'[\s\xa0]+', ' ', texto or '').strip()


def planilha(caminho):
    z = zipfile.ZipFile(caminho)
    textos = [''.join(t.text or '' for t in si.iter(NS + 't'))
              for si in ET.fromstring(z.read('xl/sharedStrings.xml')).findall(NS + 'si')]
    linhas = []
    for linha in ET.fromstring(z.read('xl/worksheets/sheet1.xml')).iter(NS + 'row'):
        d = {}
        for c in linha.findall(NS + 'c'):
            coluna = re.match(r'[A-Z]+', c.get('r')).group(0)
            v, tipo = c.find(NS + 'v'), c.get('t')
            if tipo == 's':
                d[coluna] = textos[int(v.text)]
            elif tipo == 'inlineStr':
                d[coluna] = ''.join(x.text or '' for x in c.iter(NS + 't'))
            else:
                d[coluna] = v.text if v is not None else ''
        linhas.append(d)
    return linhas


def gerar_cfop(caminho, data):
    linhas = planilha(caminho)
    cab = linhas[0]
    esperado = {'A': 'CFOP', 'D': 'indNFe', 'F': 'indTransp', 'G': 'indDevol', 'L': 'indExcIBSCBS', 'M': 'Título do CFOP'}
    for coluna, nome in esperado.items():
        if um_espaco(cab.get(coluna)) != nome:
            sys.exit(f'CFOP: coluna {coluna} = {cab.get(coluna)!r}, esperado {nome!r}; a planilha mudou de formato')
    saida = []
    for d in linhas[1:]:
        cfop = um_espaco(d.get('A'))
        if not re.fullmatch(r'[1-7]\d{3}', cfop):
            continue
        marcas = ''.join(m for coluna, m in (('D', 'n'), ('F', 't'), ('G', 'd'), ('L', 'x')) if um_espaco(d.get(coluna)) == '1')
        descricao = um_espaco(d.get('M'))
        if not descricao or um_espaco(d.get('C')):  # sem título ou com fim de vigência
            continue
        saida.append(f'{cfop}\t{marcas}\t{descricao}')
    saida.sort()
    with open(os.path.join(DESTINO, 'cfop.tsv'), 'w', encoding='utf-8', newline='\n') as f:
        f.write('# Tabela de CFOP do Portal Nacional da NF-e, IT 2023.002 v2.10, publicada em 04/09/2026.\n')
        f.write('# https://www.nfe.fazenda.gov.br/portal/listaConteudo.aspx?tipoConteudo=/NJarYc9nus=\n')
        f.write(f'# Consultada em {data}; SHA-256 do .xlsx: {sha(caminho)}\n')
        f.write('# cfop<TAB>marcas (n=indNFe, t=indTransp, d=indDevol, x=indExcIBSCBS)<TAB>título. Gerado por scripts/gerar-tabelas-fiscais.py.\n')
        f.write('\n'.join(saida) + '\n')
    print('CFOP', len(saida))


def texto_html(x):
    return um_espaco(html.unescape(re.sub(r'<[^>]+>', '', re.sub(r'</p>', ' \n', x))))


def prefixos_ncm(celula):
    """Prefixos de NCM (só dígitos) da célula do convênio; «Capítulos 72 e 73» vira os prefixos de 2 dígitos."""
    if celula.startswith('Capítulo'):
        out = []
        for a, b in re.findall(r'(\d{2})(?:\s+a\s+(\d{2}))?', celula):
            out += [f'{n:02d}' for n in range(int(a), int(b or a) + 1)]
        return out
    out = []
    for achado in re.findall(r'\d[\d.]*\d', celula):
        d = achado.replace('.', '')
        if 2 <= len(d) <= 8:
            out.append(d)
    return out


def gerar_cest(caminho, data):
    s = open(caminho, 'rb').read().decode('utf-8', 'replace')
    anexo, linhas = '', []
    for m in re.finditer(r'<tr[\s\S]*?</tr>|<p[^>]*>[\s\S]*?</p>', s):
        bloco = m.group(0)
        if not bloco.startswith('<tr'):
            g = re.match(r'^ANEXO ([IVXL]+)\b', texto_html(bloco))
            if g and 'verde' not in bloco:
                anexo = g.group(1)
            continue
        celulas = [texto_html(t) for t in re.findall(r'<td[^>]*>([\s\S]*?)</td>', bloco)]
        i = next((k for k, c in enumerate(celulas) if re.fullmatch(r'\d\d\.\d{3}\.\d\d\*?', c)), None)
        if i is None:
            continue
        classes = re.findall(r'<p[^>]*class="([^"]*)"', bloco)
        verde = bool(classes) and all('verde' in c.lower() for c in classes)  # redação revogada ou futura
        resto = celulas[i + 1:]
        while resto and not resto[-1]:  # há linhas com uma célula vazia sobrando no fim
            resto.pop()
        linhas.append((celulas[i].replace('.', '').replace('*', ''), resto[0] if len(resto) > 1 else '', resto[-1] if resto else '', verde, anexo))

    # XXVII e XXIX repetem itens dos outros anexos (bens em escala industrial não relevante e venda porta a porta).
    # Quando há duas linhas vigentes na aparência, a primeira é a redação em vigor (a seguinte vem depois da nota «redação anterior»).
    tabela = {}
    for cest, ncm, descricao, verde, anx in linhas:
        if verde or cest in tabela or anx in ('XXVII', 'XXIX'):
            continue
        tabela[cest] = (prefixos_ncm(ncm), descricao)
    # Linha sem NCM é válida: são os «não relacionados nos demais itens» (01.999.00 e 28.999.00).
    tabela = {c: v for c, v in tabela.items() if v[1].upper().rstrip('. ') != 'REVOGADO'}
    with open(os.path.join(DESTINO, 'cest.tsv'), 'w', encoding='utf-8', newline='\n') as f:
        f.write('# CEST: anexos do Convênio ICMS 142/18, texto consolidado do CONFAZ.\n')
        f.write('# https://www.confaz.fazenda.gov.br/legislacao/convenios/2018/CV142_18\n')
        f.write(f'# Consultado em {data}; SHA-256 do .html: {sha(caminho)}\n')
        f.write('# cest<TAB>prefixos de NCM separados por espaço<TAB>descrição. Gerado por scripts/gerar-tabelas-fiscais.py.\n')
        for cest in sorted(tabela):
            ncms, descricao = tabela[cest]
            f.write(f'{cest}\t{" ".join(dict.fromkeys(ncms))}\t{descricao}\n')
    print('CEST', len(tabela))


if __name__ == '__main__':
    if len(sys.argv) != 4:
        sys.exit(__doc__)
    os.makedirs(DESTINO, exist_ok=True)
    gerar_cfop(sys.argv[1], sys.argv[3])
    gerar_cest(sys.argv[2], sys.argv[3])
