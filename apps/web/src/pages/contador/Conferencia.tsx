import { rotuloOnde } from "../../lib/contabOnde";
import { msgErro } from "../../lib/erro";
import "./contador.css";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState, type ReactNode } from "react";
import { apiEmpresa } from "../../lib/contador";
import { brl, contagem, plural } from "../../lib/format";
import { fmtDataHoraCurta, fmtDiaISO } from "../../lib/datas";
import { Anexos } from "../../ui/Anexos";
import { Aviso } from "../../ui/DuasEtapasPartes";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Field, Input, Select, Spinner, useConfirm, useToast } from "../../ui/ui";
import { useModoUI } from "../../shell/modo-ui";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";

// Abas do portal do contador: Conferência (CT-08), Plano de contas (CT-06) e Pendências (CT-09). Carregadas só quando a aba abre.

const MSG_PADRAO = "Não foi possível concluir. Tente novamente.";
const msg = (e: unknown) => msgErro(e, MSG_PADRAO);
const quando = (iso: string) => fmtDataHoraCurta(iso);

type Loja = { id: string; nome: string; ie: string };
type ResumoMin = { empresa: string; escopos: string[]; lojas: Loja[] };

/** Tabela que vira lista de cartões no celular (cada célula leva o rótulo da coluna). */
function Tabela({ nome, colunas, linhas, vazio, testid }: { /** A11Y-27: o nome da tabela para o leitor de tela (o título do bloco) */ nome: string; colunas: string[]; linhas: ReactNode[][]; vazio: string; testid?: string }) {
  if (linhas.length === 0) return <p className="muted">{vazio}</p>;
  return (
    <table className="ctd-tab" aria-label={nome} data-testid={testid}>
      <thead><tr>{colunas.map((c) => <th key={c}>{c}</th>)}</tr></thead>
      <tbody>{linhas.map((l, i) => <tr key={i}>{l.map((c, j) => <td key={j} data-label={colunas[j]}>{c}</td>)}</tr>)}</tbody>
    </table>
  );
}


// ---------- CT-08: conferência ----------

type Relatorio = "icms" | "contrib" | "cfop" | "divergencias";

export function Conferencia({ mes, resumo }: { mes: string; resumo: ResumoMin }) {
  const [rel, setRel] = useState<Relatorio>("icms");
  const [loja, setLoja] = useState(resumo.lojas[0]?.id ?? "");
  const pode = resumo.escopos.includes("contab.notas.ver");
  if (!pode) return <section className="ctd-card"><Aviso tipo="warn">A empresa precisa liberar «Ver notas fiscais» para a conferência.</Aviso></section>;
  return (
    <>
      <section className="ctd-card" aria-label="Relatórios de conferência">
        <h2>Conferência do mês</h2>
        <p className="muted">Os números vêm da mesma apuração usada no SPED, sem gerar arquivo. Use para comparar com o PVA e identificar o que corrigir antes de transmitir.</p>
        <div className="ctd-form">
          <Field label="Relatório"><Select value={rel} onChange={(e) => setRel(e.target.value as Relatorio)} data-testid="conf-relatorio"
            options={[{ value: "icms", label: "Apuração do ICMS" }, { value: "contrib", label: "Apuração de PIS e Cofins" }, { value: "cfop", label: "Entradas e saídas por CFOP e CST" }, { value: "divergencias", label: "Divergências de cadastro e notas" }]} /></Field>
          {rel !== "contrib" && <Field label="Estabelecimento (uma IE)"><Select value={loja} onChange={(e) => setLoja(e.target.value)} options={resumo.lojas.map((l) => ({ value: l.id, label: `${l.nome} · IE ${l.ie || "—"}` }))} /></Field>}
        </div>
      </section>
      {rel === "icms" && <ConfICMS mes={mes} loja={loja} />}
      {rel === "contrib" && <ConfContrib mes={mes} />}
      {rel === "cfop" && <ConfCFOP mes={mes} loja={loja} />}
      {rel === "divergencias" && <ConfDivergencias mes={mes} loja={loja} />}
    </>
  );
}

function Pendencias({ lista }: { lista: { gravidade: string; texto: string; referencia?: string }[] }) {
  if (lista.length === 0) return null;
  return (
    <ul className="ctd-pend ctd-lista" aria-label="Pendências">
      {lista.map((p, i) => (<li key={i} className={p.gravidade}><b>{p.gravidade === "bloqueante" ? "Bloqueia" : "Aviso"}</b><span>{p.texto}{p.referencia ? ` (${p.referencia})` : ""}</span></li>))}
    </ul>
  );
}

function Estado({ q, children }: { q: { isPending: boolean; error: unknown; isFetching?: boolean }; children: ReactNode }) {
  if (q.isPending) return <Spinner />;
  if (q.error) return <div className="ctd-erro" role="alert">{msg(q.error)}</div>;
  return <>{children}</>;
}

function ConfICMS({ mes, loja }: { mes: string; loja: string }) {
  const q = useQuery({ queryKey: ["contador-conf-icms", mes, loja], enabled: !!loja, retry: false, queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/conferencia/icms", { params: { query: { competencia: mes, loja_id: loja } } })) });
  const d = q.data;
  return (
    <Estado q={q}>
      {d && (
        <section className="ctd-card" aria-label="Apuração do ICMS" data-testid="conf-icms">
          <h2>Apuração do ICMS de {fmtDiaISO(mes)}</h2>
          <dl className="ctd-numeros">
            <div><dt>Débitos (saídas)</dt><dd>{brl(d.debitos)}</dd></div>
            <div><dt>Créditos (entradas)</dt><dd>{brl(d.creditos)}</dd></div>
            <div><dt>Saldo credor anterior</dt><dd>{brl(d.saldo_credor_anterior)}</dd></div>
            <div><dt>ICMS a recolher</dt><dd>{brl(d.icms_recolher)}</dd></div>
            <div><dt>Saldo credor a transportar</dt><dd>{brl(d.saldo_credor_transportar)}</dd></div>
          </dl>
          <Tabela nome="Conferência dos documentos do ICMS" testid="conf-icms-docs" colunas={["Conferência", "Cabeçalhos das notas", "Itens"]} vazio=""
            linhas={[["ICMS das saídas", brl(d.saidas_cabecalho), brl(d.saidas_itens)], ["ICMS das entradas", brl(d.entradas_cabecalho), brl(d.entradas_itens)], ["ICMS-ST destacado (saídas / entradas)", brl(d.st_saidas), brl(d.st_entradas)], ["DIFAL destacado nas saídas", brl(d.difal), "—"]]} />
          <span className={`ctd-selo ${d.fecha ? "ok" : "bad"}`}>{d.fecha ? "Cabeçalhos e itens conferem" : "Cabeçalhos e itens divergem: confira as notas"}</span>
          <small>{contagem(d.documentos, "documento", "documentos")} na loja {d.loja}. {d.observacao}</small>
          <Pendencias lista={d.pendencias} />
        </section>
      )}
    </Estado>
  );
}

function ConfContrib({ mes }: { mes: string }) {
  const q = useQuery({ queryKey: ["contador-conf-contrib", mes], retry: false, queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/conferencia/contrib", { params: { query: { competencia: mes } } })) });
  const d = q.data;
  return (
    <Estado q={q}>
      {d && (
        <section className="ctd-card" aria-label="Apuração de PIS e Cofins" data-testid="conf-contrib">
          <h2>Apuração de PIS e Cofins de {fmtDiaISO(mes)}</h2>
          <Tabela nome="Apuração de PIS e Cofins" colunas={["Tributo", "Contribuição", "Crédito do mês", "Crédito de meses anteriores", "A recolher"]} vazio=""
            linhas={[["PIS", brl(d.pis.contribuicao), brl(d.pis.credito), brl(d.pis.credito_anterior), brl(d.pis.recolher)], ["Cofins", brl(d.cofins.contribuicao), brl(d.cofins.credito), brl(d.cofins.credito_anterior), brl(d.cofins.recolher)]]} />
          <small>Receita não tributada: {brl(d.receita_nao_tributada)} · {contagem(d.documentos, "documento", "documentos")} e {contagem(d.servicos, "serviço", "serviços")}. {d.observacao}</small>
          <Pendencias lista={d.pendencias} />
        </section>
      )}
    </Estado>
  );
}

function ConfCFOP({ mes, loja }: { mes: string; loja: string }) {
  const q = useQuery({ queryKey: ["contador-conf-cfop", mes, loja], enabled: !!loja, retry: false, queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/conferencia/cfop", { params: { query: { competencia: mes, loja_id: loja } } })) });
  const d = q.data;
  const op = (o: string) => (o === "saida" ? "Saída" : "Entrada");
  const { baixar, baixando } = useBaixarArquivo({ cliente: "apiEmpresa" });
  const csv = () => baixar(`/contador/conferencia/cfop/csv?competencia=${mes}&loja_id=${loja}`, { falha: MSG_PADRAO });
  return (
    <Estado q={q}>
      {d && (
        <>
          <section className="ctd-card" aria-label="Por CFOP e CST do ICMS" data-testid="conf-cfop">
            <h2>Por CFOP e CST do ICMS</h2>
            <small data-testid="conf-cfop-totais">Saídas {brl(d.total_saidas)} (líquidas de devoluções {brl(d.saidas_liquidas)}) · entradas {brl(d.total_entradas)} (líquidas de devoluções {brl(d.entradas_liquidas)}). Valor dos itens, sem notas canceladas.</small>
            <div className="ctd-acoes"><button className="btn" onClick={csv} disabled={baixando} data-testid="conf-cfop-csv">Baixar CSV</button></div>
            <Tabela nome="Por CFOP e CST do ICMS" colunas={["Operação", "CFOP", "CST", "Notas", "Valor", "Base ICMS", "ICMS", "ICMS-ST"]} vazio="Nenhuma nota no mês."
              linhas={d.cfop.map((l) => [op(l.operacao), l.devolucao ? <span key="c">{l.cfop} <span className="ctd-selo warn">Devolução</span></span> : l.cfop, l.cst, l.documentos, brl(l.valor_itens), brl(l.base_icms), brl(l.icms), brl(l.st)])} />
          </section>
          <section className="ctd-card" aria-label="Por CST de PIS e Cofins">
            <h2>Por CST de PIS e Cofins</h2>
            <Tabela nome="Por CST de PIS e Cofins" colunas={["Operação", "CST PIS", "CST Cofins", "Itens", "Base PIS", "PIS", "Base Cofins", "Cofins"]} vazio="Nenhum item no mês."
              linhas={d.pis_cofins.map((l) => [op(l.operacao), l.cst_pis || "sem CST", l.cst_cofins || "sem CST", l.itens, brl(l.base_pis), brl(l.pis), brl(l.base_cofins), brl(l.cofins)])} />
          </section>
        </>
      )}
    </Estado>
  );
}

function ConfDivergencias({ mes, loja }: { mes: string; loja: string }) {
  const q = useQuery({ queryKey: ["contador-conf-div", mes, loja], enabled: !!loja, retry: false, queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/conferencia/divergencias", { params: { query: { competencia: mes, loja_id: loja } } })) });
  const d = q.data;
  return (
    <Estado q={q}>
      {d && (
        <section className="ctd-card" aria-label="Divergências" data-testid="conf-divergencias">
          <h2>{contagem(d.bloqueantes, "divergência que bloqueia", "divergências que bloqueiam")} e {contagem(d.avisos, "aviso", "avisos")}</h2>
          <p className="muted">Cada linha indica onde a empresa faz a correção. Solicite pela aba Pendências.</p>
          <Tabela nome="Divergências" colunas={["Gravidade", "Problema", "Local", "Local da correção"]} vazio="Nada a corrigir neste mês."
            linhas={d.itens.map((p) => [<span key="g" className={`ctd-selo ${p.gravidade === "bloqueante" ? "bad" : "warn"}`}>{p.gravidade === "bloqueante" ? "Bloqueia" : "Aviso"}</span>, p.texto, p.referencia ?? "—", rotuloOnde[p.onde] ?? p.onde])} />
        </section>
      )}
    </Estado>
  );
}

// ---------- CT-06: de-para ----------

export function PlanoDeContas({ resumo }: { resumo: ResumoMin }) {
  const toast = useToast();
  const celular = useModoUI() === "celular";
  const { baixar, baixando } = useBaixarArquivo({ cliente: "apiEmpresa" });
  const qc = useQueryClient();
  const k = `contador-depara:${resumo.empresa}`;
  const [erro, setErro] = useEstadoDaTela(`${k}:erro`, "");
  const [edits, setEdits] = useEstadoDaTela<Record<string, string>>(`${k}:edits`, {});
  const [apoioEdits, setApoioEdits] = useEstadoDaTela<Record<string, string>>(`${k}:apoio`, {});
  const [sugestoes, setSugestoes] = useState<{ origem: "plano_conta" | "conta_bancaria"; id: string; nome: string; cod_cta: string; nome_cta: string; exata: boolean }[]>([]);
  const arquivo = useRef<HTMLInputElement>(null);
  const { confirm, node: confirmNode } = useConfirm();
  const [modo, setModo] = useEstadoDaTela<"depara" | "plano_contador">(`${k}:modo`, "plano_contador");
  const pode = resumo.escopos.includes("contab.financeiro.ver");
  const podeGravar = pode && resumo.escopos.includes("contab.arquivos.gerar");
  const q = useQuery({ queryKey: ["contador-depara", resumo.empresa], enabled: pode, retry: false, queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/depara")) });
  const refazer = () => qc.invalidateQueries({ queryKey: ["contador-depara"] });
  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela(`${k}:salvar`, async (itens: { origem: "plano_conta" | "conta_bancaria"; id: string; cod_cta: string; nome_cta?: string }[], apoio: { chave: never; cod_cta: string }[] = []) => {
    setErro("");
    try {
      await apiEmpresa.call(apiEmpresa.client.PUT("/contador/depara", { body: { itens, apoio } }));
      setEdits({});
      setApoioEdits({});
      setSugestoes([]);
      setErro("");
      await refazer();
      toast("De-para salvo.");
    } catch (e) { setErro(msg(e)); }
  });
  if (!pode) return <section className="ctd-card"><Aviso tipo="warn">A empresa precisa liberar «Ver o financeiro» para o de-para do plano de contas.</Aviso></section>;
  const d = q.data;
  const salvarTudo = () => salvar(
    Object.entries(edits).map(([k, cod_cta]) => { const [origem, id] = k.split(":"); return { origem: origem as "plano_conta" | "conta_bancaria", id, cod_cta }; }),
    Object.entries(apoioEdits).map(([chave, cod_cta]) => ({ chave: chave as never, cod_cta })),
  );
  const csv = () => baixar("/contador/depara/csv", { falha: MSG_PADRAO });
  /** Lê o arquivo como UTF-8; se não for (Excel antigo grava em Latin-1/Windows-1252), converte em vez de gravar caracteres quebrados. */
  const lerTexto = async (file: File) => {
    const bytes = await file.arrayBuffer();
    try { return new TextDecoder("utf-8", { fatal: true }).decode(bytes); }
    catch { toast("O arquivo não estava em UTF-8; foi convertido de Windows-1252."); return new TextDecoder("windows-1252").decode(bytes); }
  };
  const importar = async (file: File) => {
    setErro("");
    try {
      const csv = await lerTexto(file);
      const chamar = (aplicar: boolean) => apiEmpresa.call(apiEmpresa.client.POST("/contador/depara/importar", { body: { csv, modo, aplicar } }));
      const r = await chamar(false);
      setSugestoes(r.sugestoes);
      if (modo === "plano_contador") { toast(`${contagem(r.sugestoes.length, "sugestão", "sugestões")} por nome.`); return; }
      // só as linhas que ficam de fora da remoção; sem nenhuma, a frase sobre «os outros» não aparece
      const resto = Math.max(r.lidas - r.ignoradas - r.removidas, 0);
      if (r.removidas > 0 && !(await confirm("Remover mapeamentos?", `O arquivo tem ${contagem(r.removidas, "linha", "linhas")} com o código vazio: ${r.removidas === 1 ? "esse mapeamento será removido" : "esses mapeamentos serão removidos"}.${resto ? ` ${plural(resto, "O outro será salvo", `Os outros ${resto} serão salvos`)}.` : ""}`, "Importar e remover", true, "Cancelar", celular))) return;
      const g = await chamar(true);
      await refazer();
      toast(`${contagem(g.aplicadas, "conta importada", "contas importadas")}.${g.avisos.length ? ` ${contagem(g.avisos.length, "aviso", "avisos")}.` : ""}`);
      if (g.avisos.length) setErro(g.avisos.slice(0, 3).join(" "));
    } catch (e) { setErro(msg(e)); }
  };
  const valor = (k: string, atual: string) => (k in edits ? edits[k] : atual);
  return (
    <>
      {confirmNode}
      {erro && <div className="ctd-erro" role="alert">{erro}</div>}
      <section className="ctd-card" aria-label="De-para do plano de contas">
        <h2>De-para do plano de contas</h2>
        <p className="muted">Informe, para cada conta da empresa, o código da conta no plano do escritório. O código vai para o COD_CTA dos SPED e para as contas da exportação contábil. A empresa tem plano de pagamentos e recebimentos; as contas que ela não tem (clientes, fornecedores, impostos) ficam em «Contas de apoio».</p>
        {d && <small data-testid="depara-resumo">{d.mapeadas} de {d.total} {plural(d.total, "conta", "contas")} com de-para · {d.em_uso_sem_mapa} com movimento nos últimos 12 meses sem de-para · {contagem(d.apoio_sem_mapa, "conta", "contas")} de apoio sem código.</small>}
        <div className="ctd-form">
          <Field label="O arquivo é"><Select value={modo} onChange={(e) => setModo(e.target.value as "depara" | "plano_contador")} options={[{ value: "plano_contador", label: "O plano do escritório (código;nome): sugerir por nome" }, { value: "depara", label: "O de-para exportado daqui (CSV)" }]} /></Field>
          <p className="muted">O arquivo deve estar em UTF-8 (no Excel: «CSV UTF-8»). Se não estiver, o Nitrous tenta converter de Windows-1252. Limite de 5.000 linhas.</p>
          <div className="ctd-acoes">
            <input ref={arquivo} type="file" accept=".csv,.txt,text/csv,text/plain" hidden data-testid="depara-arquivo" onChange={(e) => { const f = e.target.files?.[0]; if (f) void importar(f); e.target.value = ""; }} />
            {podeGravar && <button className="btn" onClick={() => arquivo.current?.click()} data-testid="depara-importar">Importar CSV</button>}
            <button className="btn" onClick={csv} disabled={baixando} data-testid="depara-baixar">Baixar CSV</button>
          </div>
        </div>
        {sugestoes.length > 0 && (
          <div className="ctd-aviso" data-testid="depara-sugestoes">
            <b>Sugestões por nome ({sugestoes.length})</b>
            <Tabela nome="Sugestões de contas por nome" colunas={["Conta da empresa", "Conta do escritório", "Código", "Nome"]} vazio=""
              linhas={sugestoes.map((s) => [s.nome, s.nome_cta, s.cod_cta, s.exata ? "Igual" : "Parecido"])} />
            {podeGravar && <div className="ctd-acoes"><button className="btn primary" onClick={() => salvar(sugestoes.map((s) => ({ origem: s.origem, id: s.id, cod_cta: s.cod_cta, nome_cta: s.nome_cta })))} data-testid="depara-aceitar">Aceitar as {sugestoes.length} sugestões</button></div>}
          </div>
        )}
      </section>
      <section className="ctd-card" aria-label="Contas da empresa">
        <h2>Contas da empresa</h2>
        {estadoDaLista(q, false) === "erro" ? <ErroCarregar q={q} oque="as contas da empresa" /> : q.isPending ? <Spinner /> : (<>
          <AvisoAtualizar q={q} />
          <Tabela nome="Contas da empresa" testid="depara-contas" colunas={["Conta", "Tipo", "Código no plano do contador"]} vazio="Nenhuma conta."
            linhas={(d?.contas ?? []).map((c) => [
              <span key="n"><b>{c.codigo ? `${c.codigo} ` : ""}{c.nome}</b>{!c.cod_cta && c.em_uso && <small>Com movimento recente</small>}</span>,
              c.tipo === "banco" ? "Conta bancária" : c.tipo === "pagamento" ? "Pagamento" : "Recebimento",
              <Input key="i" aria-label={`Código de ${c.nome}`} value={valor(`${c.origem}:${c.id}`, c.cod_cta)} maxLength={60} disabled={!podeGravar} onChange={(e) => setEdits({ ...edits, [`${c.origem}:${c.id}`]: e.target.value })} />,
            ])} />
        </>)}
      </section>
      <section className="ctd-card" aria-label="Contas de apoio">
        <h2>Contas de apoio</h2>
        <p className="muted">Usadas nas notas da exportação e nos SPED (receita, compras) e na apuração.</p>
        <Tabela nome="Contas de apoio" testid="depara-apoio" colunas={["Conta", "Código no plano do contador"]} vazio=""
          linhas={(d?.apoio ?? []).map((a) => [a.nome, <Input key="i" aria-label={`Código de ${a.nome}`} value={a.chave in apoioEdits ? apoioEdits[a.chave] : a.cod_cta} maxLength={60} disabled={!podeGravar} onChange={(e) => setApoioEdits({ ...apoioEdits, [a.chave]: e.target.value })} />])} />
        {podeGravar ? <div className="ctd-acoes"><button className="btn primary" onClick={() => void salvarTudo()} disabled={salvando || Object.keys(edits).length + Object.keys(apoioEdits).length === 0} data-testid="depara-salvar">Salvar alterações</button></div> : <Aviso tipo="warn">A empresa precisa liberar «Gerar arquivos» para o contador salvar o de-para.</Aviso>}
      </section>
    </>
  );
}

// ---------- CT-09: checklist e pendências ----------

const tiposPend = [["nota", "Nota fiscal"], ["lancamento", "Lançamento"], ["cadastro", "Cadastro"], ["documento", "Documento"], ["outro", "Outro"]] as const;
const rotuloStatus: Record<string, string> = { aberta: "Aberta", respondida: "Respondida pela empresa", resolvida: "Resolvida" };

export function PendenciasAba({ mes, resumo, irPara }: { mes: string; resumo: ResumoMin; irPara: (aba: "sped" | "plano" | "pendencias" | "conferencia") => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const k = `contador-pend:${resumo.empresa}:${mes}`;
  const [erro, setErro] = useEstadoDaTela(`${k}:erro`, "");
  const [f, setF] = useEstadoDaTela(`${k}:form`, { tipo: "nota", referencia: "", titulo: "", mensagem: "", bloqueia: false });
  const [resposta, setResposta] = useEstadoDaTela<Record<string, string>>(`${k}:resp`, {});
  const pode = resumo.escopos.includes("contab.pendencias");
  const ck = useQuery({ queryKey: ["contador-checklist", resumo.empresa, mes], retry: false, queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/checklist", { params: { query: { competencia: mes } } })) });
  const lista = useQuery({ queryKey: ["contador-pendencias", resumo.empresa, mes], retry: false, queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/pendencias", { params: { query: { competencia: mes } } })) });
  const refazer = () => Promise.all([qc.invalidateQueries({ queryKey: ["contador-pendencias"] }), qc.invalidateQueries({ queryKey: ["contador-checklist"] }), qc.invalidateQueries({ queryKey: ["contador-resumo"] })]);
  const { executar: rodar, ocupado: rodando } = useAcaoUnicaDaTela(`${k}:acao`, async (fn: () => Promise<unknown>, ok: string) => {
    setErro("");
    try { await fn(); await refazer(); toast(ok); } catch (e) { setErro(msg(e)); }
  });
  const criar = (ev: React.FormEvent) => {
    ev.preventDefault();
    return rodar(async () => {
      await apiEmpresa.call(apiEmpresa.client.POST("/contador/pendencias", { body: { competencia: mes, tipo: f.tipo as "nota", referencia: f.referencia, titulo: f.titulo, mensagem: f.mensagem, bloqueia: f.bloqueia } }));
      setF({ tipo: "nota", referencia: "", titulo: "", mensagem: "", bloqueia: false });
      setErro("");
    }, "Pendência enviada à empresa.");
  };
  const c = ck.data;
  return (
    <>
      {erro && <div className="ctd-erro" role="alert">{erro}</div>}
      <section className="ctd-card" aria-label="Checklist do fechamento" data-testid="checklist">
        <h2>Checklist de {fmtDiaISO(mes)}</h2>
        {ck.isPending ? <Spinner /> : ck.error ? <div className="ctd-erro" role="alert">{msg(ck.error)}</div> : c && (
          <>
            <span className={`ctd-selo ${c.pronto ? "ok" : "bad"}`} data-testid="checklist-situacao">{c.pronto ? "Nenhuma pendência impede o fechamento" : `${contagem(c.pendentes, "item impede", "itens impedem")} o fechamento`}{c.avisos ? ` · ${contagem(c.avisos, "aviso", "avisos")}` : ""}</span>
            <ul className="ctd-lista">
              {c.itens.map((i) => (
                <li key={i.codigo} data-testid={`check-${i.codigo}`}>
                  <div><b>{i.titulo}</b><small>{i.detalhe}</small>{i.rota_empresa && i.status !== "ok" && <small>A correção é feita pela empresa: {i.rota_empresa}</small>}</div>
                  <span className={`ctd-selo ${i.status === "ok" ? "ok" : i.status === "pendente" ? "bad" : "warn"}`}>{i.status === "ok" ? "Em ordem" : i.status === "pendente" ? "Impeditivo" : "Atenção"}</span>
                  {i.aba_portal && i.status !== "ok" && <button className="btn" onClick={() => irPara(i.aba_portal as "sped")}>Abrir</button>}
                </li>
              ))}
            </ul>
          </>
        )}
      </section>
      <section className="ctd-card" aria-label="Pendências com a empresa">
        <h2>Pendências com a empresa</h2>
        {pode ? (
          <form className="ctd-form" onSubmit={criar} aria-label="Nova pendência">
            <Field label="Tipo"><Select value={f.tipo} onChange={(e) => setF({ ...f, tipo: e.target.value })} options={tiposPend.map(([v, l]) => ({ value: v, label: l }))} /></Field>
            <Field label="Referência" hint="Número da nota ou do lançamento."><Input value={f.referencia} maxLength={120} onChange={(e) => setF({ ...f, referencia: e.target.value })} /></Field>
            <Field label="Providências da empresa" span={2}><Input value={f.titulo} maxLength={120} onChange={(e) => setF({ ...f, titulo: e.target.value })} data-testid="pend-titulo" /></Field>
            <Field label="Mensagem" span={2}><textarea className="input" rows={3} maxLength={2000} value={f.mensagem} onChange={(e) => setF({ ...f, mensagem: e.target.value })} /></Field>
            <label style={{ display: "flex", gap: 10, alignItems: "center", minHeight: 44 }}><input type="checkbox" checked={f.bloqueia} onChange={(e) => setF({ ...f, bloqueia: e.target.checked })} style={{ width: 22, height: 22 }} /> Impede o SPED e o fechamento até a baixa</label>
            <div className="ctd-acoes"><button className="btn primary" disabled={f.titulo.trim().length < 3 || rodando} data-testid="pend-enviar">Enviar à empresa</button></div>
          </form>
        ) : <Aviso tipo="warn">A empresa não liberou «Pendências com a empresa». Você ainda vê as que ela abrir.</Aviso>}
        {estadoDaLista(lista, false) === "erro" ? <ErroCarregar q={lista} oque="as pendências" /> : lista.isPending ? <Spinner /> : (<>
          <AvisoAtualizar q={lista} />
          <ul className="ctd-lista" data-testid="pend-lista">
            {lista.data?.map((p) => (
              <li key={p.id} data-testid="pend-item" style={{ alignItems: "stretch" }}>
                <div>
                  <b>{p.titulo}</b>
                  <small>{[tiposPend.find(([v]) => v === p.tipo)?.[1], p.referencia, `aberta por ${p.criada_por_nome || p.criada_por}`, quando(p.criado_em)].filter(Boolean).join(" · ")}</small>
                  <ul className="ctd-msgs">{p.mensagens.map((m) => <li key={m.id}><b>{m.autor_nome || m.autor_tipo}</b> <small>{quando(m.criado_em)}</small><div>{m.texto}</div></li>)}</ul>
                  <div className="ctd-anexos">
                    <Anexos entidade="contab_pendencia" id={p.id} variante="cartao" podeEditar={false} podeEnviar={p.status !== "resolvida" && pode} fonte={{
                      itens: p.anexos, cliente: "apiEmpresa", atualizar: refazer,
                      enviar: (arquivo) => apiEmpresa.upload(`/contador/pendencias/${p.id}/anexos`, arquivo),
                      caminho: (anexo) => `/contador/pendencias/${p.id}/anexos/${anexo}`,
                    }} />
                  </div>
                  {p.status !== "resolvida" && pode && (
                    <div className="ctd-acoes">
                      <div className="f"><Input aria-label="Responder" placeholder="Escrever uma mensagem" value={resposta[p.id] ?? ""} onChange={(e) => setResposta({ ...resposta, [p.id]: e.target.value })} /></div>
                      <button className="btn" disabled={rodando || !(resposta[p.id] ?? "").trim()} onClick={() => void rodar(async () => { await apiEmpresa.call(apiEmpresa.client.POST("/contador/pendencias/{id}/mensagens", { params: { path: { id: p.id } }, body: { texto: resposta[p.id] } })); setResposta({ ...resposta, [p.id]: "" }); }, "Mensagem enviada.")}>Responder</button>
                      <button className="btn" disabled={rodando} onClick={() => void rodar(() => apiEmpresa.call(apiEmpresa.client.POST("/contador/pendencias/{id}/resolver", { params: { path: { id: p.id } } })), "Pendência resolvida.")} data-testid="pend-resolver">Registrar baixa</button>
                    </div>
                  )}
                </div>
                <span className="ctd-selos"><span className={`ctd-selo ${p.status === "resolvida" ? "ok" : p.status === "respondida" ? "warn" : ""}`}>{rotuloStatus[p.status]}</span>{p.bloqueia && p.status !== "resolvida" && <span className="ctd-selo bad">Impede SPED e fechamento</span>}</span>
              </li>
            ))}
            {lista.data?.length === 0 && <li><div className="muted">Nenhuma pendência neste mês.</div></li>}
          </ul>
        </>)}
      </section>
    </>
  );
}
