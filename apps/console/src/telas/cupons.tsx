import { useEffect, useRef, useState, type ReactNode } from "react";
import { decimalApi } from "@nitrous/numeros";
import { copiarTexto } from "../../../web/src/lib/copiar.ts";
import { decimalEditavel } from "../../../web/src/lib/numeros.ts";
import { ApiError, get, msgErro, post, put } from "../api";
import { brl, cnpj, data, dataHora, num } from "../format";
import type { EmpresasPagina } from "../tipos";
import { Camada, Chip, ErroCaixa, Estado, Icone, Kpi, Vazio, useCarga, useDebounce, useToast, type Tom } from "../ui";
import { ModalMotivo } from "./motivo";
import { usePlanos } from "./planos";
import type { Cupom, CuponsPagina, ResumoCupons, Retirada, SituacaoCupom, TipoCupom, UsoCupom, UsosPagina } from "./cupons.tipos";
import "./cupons.css";

// SAAS-05: cupons do Nitrous (não se confundem com os cupons das lojas). Nada é cobrado: os descontos ficam registrados no uso.

const TIPOS: Record<TipoCupom, string> = {
  percentual: "Desconto percentual", valor: "Desconto em valor", meses_gratis: "Meses sem mensalidade", preco_mantido: "Preço do plano mantido",
  teste_ampliado: "Período de teste ampliado", modulo_incluido: "Serviço incluído", liberacao: "Liberação sem pagamento",
};
const SITUACAO: Record<SituacaoCupom, { rotulo: string; tom: Tom }> = {
  ativo: { rotulo: "Ativo", tom: "ok" }, programado: { rotulo: "Programado", tom: "info" }, vencido: { rotulo: "Vencido", tom: "" },
  esgotado: { rotulo: "Esgotado", tom: "" }, pausado: { rotulo: "Pausado", tom: "warn" }, encerrado: { rotulo: "Encerrado", tom: "" },
};
const FILTROS = [["", "Todos"], ["ativos", "Ativos"], ["pausados", "Pausados"], ["encerrados", "Finalizados"]] as const;
const NA_COBRANCA: TipoCupom[] = ["percentual", "valor", "meses_gratis", "preco_mantido"];
const AVISO_COBRANCA = "Descontos, meses sem mensalidade e preço mantido passam a valer quando a cobrança começar. Nada é cobrado agora. Os descontos se aplicam somente ao ciclo mensal.";
const avisoLiberacao = (semPrazo: boolean) => `A liberação vale somente para empresa em teste. ${semPrazo
  ? "Sem data final, a empresa passa a ativa, com os limites do plano aplicados."
  : "Com data final, os limites do plano não são aplicados e, depois dessa data, a empresa passa para somente consulta. Um período de teste mais longo é mantido."}`;

// data sem hora («AAAA-MM-DD»): o meio-dia evita que o fuso mude o dia
const dia = (ymd: string) => data(`${ymd}T12:00:00-03:00`);
const validade = (c: Cupom) =>
  c.valido_de && c.valido_ate ? `${dia(c.valido_de)} a ${dia(c.valido_ate)}` : c.valido_ate ? `Até ${dia(c.valido_ate)}` : c.valido_de ? `A partir de ${dia(c.valido_de)}` : "Sem data final";
const usos = (c: Cupom) => (c.max_usos ? `${num(c.usos)} de ${num(c.max_usos)}` : num(c.usos));
const chip = (c: Cupom) => <Chip tom={SITUACAO[c.situacao].tom}>{SITUACAO[c.situacao].rotulo}</Chip>;

/** Campo do corpo que a API recusou → mensagem. */
function errosDaApi(e: unknown): Record<string, string> {
  const saida: Record<string, string> = {};
  if (e instanceof ApiError) for (const x of e.problem.errors ?? []) {
    const campo = x.location?.split(".").pop();
    if (campo && x.message) saida[campo] = x.message;
  }
  return saida;
}

const focar = (id: string) => requestAnimationFrame(() => document.getElementById(id)?.focus());

const MotivoDoErro = ({ id, erro }: { id: string; erro?: string }) => (erro ? <span className="cupom-erro" id={`${id}-erro`}>{erro}</span> : null);
const aria = (id: string, erro?: string) => ({ id, "aria-invalid": erro ? true : undefined, "aria-describedby": erro ? `${id}-erro` : undefined });

function Campo({ id, rotulo, erro, ajuda, children }: { id: string; rotulo: string; erro?: string; ajuda?: string; children: ReactNode }) {
  return (
    <div className="field">
      <label htmlFor={id}>{rotulo}</label>
      {children}
      {ajuda ? <span className="hint">{ajuda}</span> : null}
      <MotivoDoErro id={id} erro={erro} />
    </div>
  );
}

function useCopiar() {
  const toast = useToast();
  return (c: Cupom) => {
    void copiarTexto(c.link).then((copiou) => toast(copiou ? "Link de cadastro copiado" : "Não foi possível copiar. Abra o cupom e copie o link manualmente."));
  };
}

// busca, filtros e página ficam no endereço: recarregar ou voltar não os perde
const doEndereco = () => new URLSearchParams(location.hash.split("?")[1] ?? "");

export function CuponsTela() {
  const [q, setQ] = useState(() => doEndereco().get("q") ?? "");
  const busca = useDebounce(q, 300);
  const [situacao, setSituacao] = useState(() => doEndereco().get("situacao") ?? "");
  const [tipo, setTipo] = useState(() => doEndereco().get("tipo") ?? "");
  const [pagina, setPagina] = useState(() => Number(doEndereco().get("pagina")) || 1);
  useEffect(() => {
    const p = new URLSearchParams(Object.entries({ q: busca, situacao, tipo, pagina: pagina > 1 ? String(pagina) : "" }).filter(([, v]) => v));
    history.replaceState(history.state, "", `#cupons${p.size ? `?${p}` : ""}`);
  }, [busca, situacao, tipo, pagina]);
  const [aberto, setAberto] = useState<Cupom | null>(null);
  const [criando, setCriando] = useState(false);
  const copiar = useCopiar();
  const resumo = useCarga(() => get<ResumoCupons>("/plataforma/cupons/resumo"), []);
  const lista = useCarga(() => {
    const p = new URLSearchParams({ page: String(pagina), per_page: "25" });
    if (busca) p.set("q", busca);
    if (situacao) p.set("situacao", situacao);
    if (tipo) p.set("tipo", tipo);
    return get<CuponsPagina>("/plataforma/cupons?" + p);
  }, [busca, situacao, tipo, pagina]);
  const recarregar = () => { lista.recarregar(); resumo.recarregar(); };
  const r = resumo.dados;
  const filtrando = !!(busca || situacao || tipo);
  return (
    <section className="scr cupons" aria-labelledby="h-cupons">
      <div className="page-head">
        <h1 id="h-cupons">Cupons</h1>
        <div className="actions"><button className="btn primary" onClick={() => setCriando(true)}>Criar cupom</button></div>
      </div>
      {resumo.erro && !r ? <div style={{ marginBottom: 14 }}><ErroCaixa erro={resumo.erro} tentar={resumo.recarregar} /></div> : (
        <div className="grid">
          <Kpi classe="s4" rotulo="Cupons ativos" valor={r ? num(r.ativos) : "—"} sub={r?.vencem_em_7_dias ? `${num(r.vencem_em_7_dias)} ${r.vencem_em_7_dias === 1 ? "vence" : "vencem"} nos próximos 7 dias` : undefined} />
          <Kpi classe="s4" rotulo="Empresas com cupom" valor={r ? num(r.empresas_com_cupom) : "—"} />
          <Kpi classe="s4" rotulo="Empresas liberadas sem pagamento" valor={r ? num(r.liberadas_sem_pagamento) : "—"} />
        </div>
      )}
      <div className="card">
        <div className="toolbar">
          <input className="in" type="search" name="q" autoComplete="off" placeholder="Buscar por código ou parceiro…" aria-label="Buscar cupom" value={q} onChange={(e) => { setQ(e.target.value); setPagina(1); }} />
          <div className="seg" role="group" aria-label="Situação do cupom">
            {FILTROS.map(([v, rotulo]) => <button key={v} type="button" aria-pressed={situacao === v} onClick={() => { setSituacao(v); setPagina(1); }}>{rotulo}</button>)}
          </div>
          <select className="sel" name="tipo" aria-label="Tipo de benefício" value={tipo} onChange={(e) => { setTipo(e.target.value); setPagina(1); }}>
            <option value="">Todos os benefícios</option>
            {Object.entries(TIPOS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
          </select>
        </div>
        <Estado c={lista} linhas={4}>{(p) => p.items.length === 0 ? (
          <div className="card-b">
            <Vazio titulo={filtrando ? "Nenhum cupom com esses filtros" : "Nenhum cupom criado"} texto={filtrando ? "Altere a busca ou os filtros." : "Crie o primeiro cupom para empresas novas ou já cadastradas."}>
              {filtrando ? <button className="btn sm" onClick={() => { setQ(""); setSituacao(""); setTipo(""); setPagina(1); }}>Limpar filtros</button> : null}
            </Vazio>
          </div>
        ) : (
          <>
            <div className="tw stack">
              <table className="tbl-cards">
                <thead><tr><th>Cupom</th><th>Benefício</th><th className="r">Usos</th><th>Validade</th><th>Situação</th><th><span className="sr">Ações</span></th></tr></thead>
                <tbody>
                  {p.items.map((c) => (
                    <tr key={c.id}>
                      <td><span className="cupom-codigo">{c.codigo}</span>{c.parceiro ? <span className="sub">{c.parceiro}</span> : null}</td>
                      <td data-l="Benefício" className="largo">{c.descricao}</td>
                      <td data-l="Usos" className="r num">{usos(c)}</td>
                      <td data-l="Validade">{validade(c)}</td>
                      <td data-l="Situação">{chip(c)}</td>
                      <td className="largo">
                        <div className="cupom-acoes">
                          <button className="btn sm" aria-label={`Copiar link do cupom ${c.codigo}`} onClick={() => copiar(c)}>Copiar link</button>
                          <button className="btn sm" aria-label={`Abrir cupom ${c.codigo}`} onClick={() => setAberto(c)}>Abrir cupom</button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {p.total > p.per_page ? (
              <div className="pager">
                <span className="grow num">Página {p.page} de {Math.ceil(p.total / p.per_page)}</span>
                <button className="btn sm" disabled={p.page <= 1} onClick={() => setPagina(p.page - 1)}>Anterior</button>
                <button className="btn sm" disabled={p.page * p.per_page >= p.total} onClick={() => setPagina(p.page + 1)}>Próxima</button>
              </div>
            ) : null}
          </>
        )}</Estado>
        <p className="note">{AVISO_COBRANCA}</p>
      </div>
      {criando ? <Formulario fechar={() => setCriando(false)} feito={(c) => { setCriando(false); recarregar(); setAberto(c); }} /> : null}
      <Ficha cupom={aberto} fechar={() => setAberto(null)} aoMudar={(c) => { setAberto(c); recarregar(); }} />
    </section>
  );
}

// ---------- criar e editar ----------

type Duracao = "meses" | "data" | "sem_prazo";

function Formulario({ cupom, fechar, feito }: { cupom?: Cupom; fechar: () => void; feito: (c: Cupom) => void }) {
  const toast = useToast();
  const planos = usePlanos();
  const servicos = useCarga(() => get<{ itens: { codigo: string; nome: string; ativo: boolean }[] }>("/plataforma/servicos"), []);
  const travado = !!cupom && cupom.usos > 0;
  const [f, setF] = useState({
    tipo: (cupom?.tipo ?? "percentual") as TipoCupom,
    percentual: decimalEditavel(cupom?.percentual, 0), valor: decimalEditavel(cupom?.valor, 2), meses: cupom?.meses ? String(cupom.meses) : "", dias: cupom?.dias ? String(cupom.dias) : "",
    servico: cupom?.servico ?? "", plano: cupom?.plano ?? "", ate: cupom?.ate ?? "",
    duracao: (cupom?.sem_prazo ? "sem_prazo" : cupom?.ate ? "data" : "meses") as Duracao,
    codigo: "", max_usos: cupom?.max_usos ? String(cupom.max_usos) : "", valido_de: cupom?.valido_de ?? "", valido_ate: cupom?.valido_ate ?? "",
    planos: cupom?.planos ?? [], publico: cupom?.publico ?? "novas", um_por_cnpj: cupom?.um_por_cnpj ?? true, acumulavel: cupom?.acumulavel ?? false,
    parceiro: cupom?.parceiro ?? "", motivo: "", codigo_autenticador: "",
  });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  // o campo alterado perde o erro anterior
  const muda = <K extends keyof typeof f>(k: K, v: (typeof f)[K]) => {
    setF((x) => ({ ...x, [k]: v }));
    setErros(({ [k]: _, ...resto }) => resto);
  };
  const liberacao = f.tipo === "liberacao";
  // o que cada benefício aceita como duração; a primeira é a padrão
  const duracoes: Duracao[] = liberacao ? ["data", "sem_prazo"] : f.tipo === "modulo_incluido" ? ["meses", "data", "sem_prazo"]
    : f.tipo === "meses_gratis" ? ["meses"] : f.tipo === "teste_ampliado" ? [] : ["meses", "sem_prazo"];
  const duracao = duracoes.includes(f.duracao) ? f.duracao : duracoes[0];

  function conferir() {
    const e: Record<string, string> = {};
    if (f.tipo === "percentual" && !f.percentual.trim()) e.percentual = "Informe o percentual de desconto.";
    if (f.tipo === "valor" && !f.valor.trim()) e.valor = "Informe o valor do desconto.";
    if (f.tipo === "teste_ampliado" && !f.dias) e.dias = "Informe o período de teste em dias.";
    if (f.tipo === "modulo_incluido" && !f.servico) e.servico = "Selecione o serviço incluído.";
    if (liberacao && !f.plano) e.plano = "Selecione o plano liberado.";
    if (duracao === "meses" && !f.meses) e.meses = "Informe a duração em meses.";
    if (duracao === "data" && !f.ate) e.ate = "Informe a data final do benefício.";
    if (f.motivo.trim().length < 10) e.motivo = "Informe o motivo com pelo menos 10 caracteres.";
    if (liberacao && !cupom && !f.codigo_autenticador.trim()) e.codigo_autenticador = "Informe o código do aplicativo autenticador.";
    return e;
  }

  function apontar(e: Record<string, string>) {
    setErros(e);
    const primeiro = Object.keys(e)[0];
    if (primeiro) focar(`cp-${primeiro}`);
  }

  async function salvar() {
    const local = conferir();
    setErro("");
    apontar(local);
    if (Object.keys(local).length) return;
    const corpo = {
      tipo: f.tipo, codigo: cupom || liberacao ? "" : f.codigo,
      percentual: f.tipo === "percentual" ? decimalApi(f.percentual) : "", valor: f.tipo === "valor" ? decimalApi(f.valor) : "",
      meses: duracao === "meses" ? Number(f.meses) : 0, dias: f.tipo === "teste_ampliado" ? Number(f.dias) : 0,
      servico: f.tipo === "modulo_incluido" ? f.servico : "", plano: liberacao ? f.plano : "",
      ate: duracao === "data" ? f.ate : "", sem_prazo: duracao === "sem_prazo",
      planos: liberacao ? [] : f.planos, max_usos: liberacao || !f.max_usos ? 0 : Number(f.max_usos),
      valido_de: f.valido_de, valido_ate: f.valido_ate, publico: f.publico, um_por_cnpj: f.um_por_cnpj && !liberacao, acumulavel: f.acumulavel,
      parceiro: f.parceiro, motivo: f.motivo.trim(), codigo_autenticador: liberacao ? f.codigo_autenticador.trim() : "", versao: cupom?.versao ?? 0,
    };
    setOcupado(true);
    try {
      const c = cupom ? await put<Cupom>(`/plataforma/cupons/${cupom.id}`, corpo) : await post<Cupom>("/plataforma/cupons", corpo);
      toast(cupom ? "Cupom salvo" : "Cupom criado");
      feito(c);
    } catch (x) {
      const campos = errosDaApi(x);
      apontar(campos);
      // o erro de campo já aparece no campo; o restante, no rodapé
      if (!Object.keys(campos).some((k) => document.getElementById(`cp-${k}`))) setErro(msgErro(x, "Não foi possível salvar o cupom."));
    } finally {
      setOcupado(false);
    }
  }

  const texto = (k: "percentual" | "valor" | "meses" | "dias" | "codigo" | "max_usos" | "parceiro" | "codigo_autenticador", rotulo: string, extra: { max?: number; modo?: "numeric" | "decimal"; ajuda?: string; travado?: boolean } = {}) => (
    <Campo id={`cp-${k}`} rotulo={rotulo} erro={erros[k]} ajuda={extra.ajuda}>
      <input {...aria(`cp-${k}`, erros[k])} className="in" name={k} value={f[k]} maxLength={extra.max} inputMode={extra.modo} disabled={extra.travado} autoComplete="off" spellCheck={false}
        onChange={(e) => muda(k, extra.modo === "numeric" ? e.target.value.replace(/\D/g, "") : e.target.value)} />
    </Campo>
  );
  const dataCampo = (k: "ate" | "valido_de" | "valido_ate", rotulo: string, ajuda?: string, bloqueado?: boolean) => (
    <Campo id={`cp-${k}`} rotulo={rotulo} erro={erros[k]} ajuda={ajuda}>
      <input {...aria(`cp-${k}`, erros[k])} className="in" name={k} type="date" value={f[k]} disabled={bloqueado} onChange={(e) => muda(k, e.target.value)} />
    </Campo>
  );
  const marca = (rotulo: string, marcado: boolean, aoMudar: (v: boolean) => void, chave?: string) => (
    <label key={chave} className="cupom-marca"><input type="checkbox" name="marca" checked={marcado} onChange={(e) => aoMudar(e.target.checked)} /><span>{rotulo}</span></label>
  );
  const NOME_DURACAO: Record<Duracao, string> = { meses: "Por meses", data: "Até uma data", sem_prazo: "Sem prazo" };

  return (
    <Camada aberta tipo="modal" larga fechar={fechar} rotuloId="m-cupom">
      <h2 id="m-cupom">{cupom ? `Editar cupom ${cupom.codigo}` : "Criar cupom"}</h2>
      <div className="cupom-form">
        {travado ? <p className="hint">O benefício não pode ser alterado depois do primeiro uso.</p> : null}
        <fieldset disabled={travado}>
          <legend className="sr">Benefício do cupom</legend>
          <div className="frm2">
            <Campo id="cp-tipo" rotulo="Benefício" erro={erros.tipo}>
              <select {...aria("cp-tipo", erros.tipo)} className="sel" name="tipo" data-foco value={f.tipo} onChange={(e) => { muda("tipo", e.target.value as TipoCupom); setErros({}); }}>
                {Object.entries(TIPOS).filter(([k]) => !cupom || (k === "liberacao") === (cupom.tipo === "liberacao")).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
              </select>
            </Campo>
            {f.tipo === "percentual" ? texto("percentual", "Percentual de desconto (%)", { modo: "decimal", max: 7 }) : null}
            {f.tipo === "valor" ? texto("valor", "Valor do desconto (R$)", { modo: "decimal", max: 12 }) : null}
            {f.tipo === "teste_ampliado" ? texto("dias", "Período de teste em dias", { modo: "numeric", max: 3 }) : null}
            {f.tipo === "modulo_incluido" ? (
              <Campo id="cp-servico" rotulo="Serviço incluído" erro={erros.servico}>
                <select {...aria("cp-servico", erros.servico)} className="sel" name="servico" value={f.servico} onChange={(e) => muda("servico", e.target.value)}>
                  <option value="">Selecione</option>
                  {servicos.dados?.itens.filter((s) => s.ativo).map((s) => <option key={s.codigo} value={s.codigo}>{s.nome}</option>)}
                </select>
              </Campo>
            ) : null}
            {liberacao ? (
              <Campo id="cp-plano" rotulo="Plano liberado" erro={erros.plano}>
                <select {...aria("cp-plano", erros.plano)} className="sel" name="plano" value={f.plano} onChange={(e) => muda("plano", e.target.value)}>
                  <option value="">Selecione</option>
                  {planos.ativos.map((p) => <option key={p.codigo} value={p.codigo}>{p.nome}</option>)}
                </select>
              </Campo>
            ) : null}
          </div>
          {duracoes.length > 1 ? (
            <div className="field">
              <span id="cp-duracao-r">Duração do benefício</span>
              <div className="seg" role="group" aria-labelledby="cp-duracao-r">
                {duracoes.map((d) => <button key={d} type="button" aria-pressed={duracao === d} onClick={() => muda("duracao", d)}>{NOME_DURACAO[d]}</button>)}
              </div>
            </div>
          ) : null}
          {duracao === "meses" || duracao === "data" ? (
            <div className="frm2">
              {duracao === "meses" ? texto("meses", "Duração em meses", { modo: "numeric", max: 2 }) : dataCampo("ate", "Data final do benefício")}
            </div>
          ) : null}
        </fieldset>
        {NA_COBRANCA.includes(f.tipo) ? <p className="hint">{AVISO_COBRANCA}</p> : null}
        {liberacao ? <p className="cupom-aviso">{avisoLiberacao(duracao === "sem_prazo")} O código é sorteado e vale para um único uso.</p> : null}

        <div className="frm2">
          {!cupom && !liberacao ? texto("codigo", "Código do cupom", { max: 32, ajuda: "Em branco, o código é sorteado." }) : null}
          {!liberacao ? texto("max_usos", "Limite de usos", { modo: "numeric", max: 6, ajuda: "Em branco, sem limite." }) : null}
          {dataCampo("valido_de", "Início da validade", "Opcional.")}
          {dataCampo("valido_ate", "Fim da validade", "Opcional. Vale até o fim do dia, no horário de Brasília.")}
          <Campo id="cp-publico" rotulo="Empresas que podem usar" erro={erros.publico}>
            <select {...aria("cp-publico", erros.publico)} className="sel" name="publico" value={f.publico} onChange={(e) => muda("publico", e.target.value as "novas" | "todas")}>
              <option value="novas">Somente empresas novas</option>
              <option value="todas">Empresas novas e já cadastradas</option>
            </select>
          </Campo>
          {texto("parceiro", "Parceiro", { max: 80, ajuda: "Opcional." })}
        </div>

        {!liberacao ? (
          <fieldset>
            <legend id="cp-planos" tabIndex={-1}>Planos aceitos (nenhum marcado = todos)</legend>
            <div className="cupom-marcas">
              {planos.ativos.map((p) => marca(p.nome, f.planos.includes(p.codigo), (v) => muda("planos", v ? [...f.planos, p.codigo] : f.planos.filter((x) => x !== p.codigo)), p.codigo))}
            </div>
            <MotivoDoErro id="cp-planos" erro={erros.planos} />
          </fieldset>
        ) : null}
        <div className="cupom-marcas">
          {!liberacao ? marca("Um uso por CNPJ", f.um_por_cnpj, (v) => muda("um_por_cnpj", v)) : null}
          {marca("Acumula com outros cupons", f.acumulavel, (v) => muda("acumulavel", v))}
        </div>

        <Campo id="cp-motivo" rotulo="Motivo (obrigatório, mín. 10 caracteres)" erro={erros.motivo} ajuda="A ação é registrada na auditoria.">
          <textarea {...aria("cp-motivo", erros.motivo)} name="motivo" className="ta" maxLength={300} value={f.motivo} onChange={(e) => muda("motivo", e.target.value)} />
        </Campo>
        {liberacao ? texto("codigo_autenticador", "Código do aplicativo autenticador", { modo: "numeric", max: 6, ajuda: cupom ? "Exigido somente para alterar o benefício." : undefined }) : null}
      </div>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
      <div className="foot">
        <button className="btn" onClick={fechar}>Cancelar</button>
        <button className="btn primary" aria-busy={ocupado} disabled={ocupado} onClick={salvar}>{cupom ? "Salvar cupom" : "Criar cupom"}</button>
      </div>
    </Camada>
  );
}

// ---------- ficha do cupom ----------

type Acao = "editar" | "pausar" | "reativar" | "encerrar" | "prorrogar" | "excluir" | "aplicar";

function Ficha({ cupom, fechar, aoMudar }: { cupom: Cupom | null; fechar: () => void; aoMudar: (c: Cupom | null) => void }) {
  const toast = useToast();
  const copiar = useCopiar();
  const planos = usePlanos().nomes;
  const [acao, setAcao] = useState<Acao | null>(null);
  const [retirar, setRetirar] = useState<UsoCupom | null>(null);
  // a página dos usos é de um cupom só: outro cupom começa na primeira
  const [pag, setPag] = useState({ id: "", n: 1 });
  const pagina = pag.id === cupom?.id ? pag.n : 1;
  const setPagina = (n: number) => setPag({ id: cupom?.id ?? "", n });
  const lista = useCarga(() => (cupom ? get<UsosPagina>(`/plataforma/cupons/${cupom.id}/usos?page=${pagina}&per_page=20`) : Promise.resolve(undefined as never)), [cupom?.id, cupom?.usos, pagina]);
  // com o plano fora do cadastro público, o servidor descarta o cupom do link: a ficha precisa dizer
  const cadastro = useCarga(() => (cupom ? get<{ ligado: boolean }>("/plataforma/cadastro-planos") : Promise.resolve(undefined as never)), [cupom?.id]);
  const c = cupom;
  const mudou = (novo: Cupom, aviso: string) => { setAcao(null); toast(aviso); aoMudar(novo); };
  const estado = (verbo: "pausar" | "reativar" | "encerrar", titulo: string, texto: string, botao: string, aviso: string) =>
    acao === verbo && c ? (
      <ModalMotivo id={`m-cp-${verbo}`} titulo={titulo} texto={texto} botao={botao} perigo={verbo === "encerrar"} fechar={() => setAcao(null)}
        aoConfirmar={async (motivo) => mudou(await post<Cupom>(`/plataforma/cupons/${c.id}/${verbo}`, { motivo, versao: c.versao }), aviso)} />
    ) : null;
  return (
    <>
      <Camada aberta={!!c} fechar={fechar} tipo="drawer" rotuloId="dr-cupom">
        <div className="dr-h">
          <div style={{ flex: 1, minWidth: 0 }}>
            <h2 id="dr-cupom" style={{ fontSize: 18, fontWeight: 600, overflowWrap: "anywhere" }}>Cupom {c?.codigo}</h2>
            {c ? <div style={{ marginTop: 6 }}>{chip(c)}</div> : null}
          </div>
          <button className="icon-btn" onClick={fechar} aria-label="Fechar" data-foco><Icone nome="x" /></button>
        </div>
        {c ? (
          <div className="dr-b">
            <div>
              <h3>Condições do cupom</h3>
              <dl className="kv resumo cupom-cond">
                <dt>Benefício</dt><dd>{c.descricao}</dd>
                <dt>Validade</dt><dd>{validade(c)}</dd>
                <dt>Usos</dt><dd>{usos(c)}</dd>
                <dt>Planos aceitos</dt><dd>{c.planos.length ? c.planos.map((p) => planos[p] ?? p).join(", ") : "Todos"}</dd>
                <dt>Empresas que podem usar</dt><dd>{c.publico === "todas" ? "Novas e já cadastradas" : "Somente novas"}</dd>
                <dt>Um uso por CNPJ</dt><dd>{c.um_por_cnpj ? "Sim" : "Não"}</dd>
                <dt>Acumula com outros cupons</dt><dd>{c.acumulavel ? "Sim" : "Não"}</dd>
                {c.parceiro ? <><dt>Parceiro</dt><dd>{c.parceiro}</dd></> : null}
              </dl>
              {NA_COBRANCA.includes(c.tipo) ? <p className="hint">{AVISO_COBRANCA}</p> : null}
              {c.tipo === "liberacao" ? <p className="hint">{avisoLiberacao(c.sem_prazo)}</p> : null}
            </div>
            <div className="field">
              <label htmlFor="cp-link">Link de cadastro</label>
              <input id="cp-link" className="in mono" readOnly value={c.link} onFocus={(e) => e.target.select()} />
              <button className="btn" onClick={() => copiar(c)}>Copiar link</button>
              {cadastro.dados?.ligado === false ? <p className="cupom-aviso">«Plano no cadastro público» está desativado: o link de cadastro não aplica o cupom. Para ativar, abra «Planos».</p> : null}
            </div>
            <div className="dr-act cupom-atos">
              {c.estado === "ativo" ? <button className="btn primary" onClick={() => setAcao("aplicar")}>Aplicar a uma empresa</button> : null}
              {c.estado !== "encerrado" ? <button className="btn" onClick={() => setAcao("editar")}>Editar cupom</button> : null}
              {c.estado !== "encerrado" && c.valido_ate ? <button className="btn" onClick={() => setAcao("prorrogar")}>Prorrogar validade</button> : null}
              {c.estado === "ativo" ? <button className="btn" onClick={() => setAcao("pausar")}>Pausar cupom</button> : null}
              {c.estado === "pausado" ? <button className="btn" onClick={() => setAcao("reativar")}>Reativar cupom</button> : null}
              {c.estado !== "encerrado" ? <button className="btn danger" onClick={() => setAcao("encerrar")}>Encerrar cupom</button> : null}
              {c.usos === 0 ? <button className="btn danger" onClick={() => setAcao("excluir")}>Excluir cupom</button> : null}
            </div>
            <div>
              <h3>Empresas que usaram o cupom</h3>
              <Estado c={lista}>{(p) => p.items.length === 0 ? <p className="note">Nenhuma empresa usou este cupom.</p> : (
                <>
                  <ul className="cupom-usos">
                    {p.items.map((u) => (
                      <li key={u.id}>
                        <b>{u.empresa}</b>
                        <small>{[u.cnpj ? `CNPJ ${cnpj(u.cnpj)}` : "", u.origem === "cadastro" ? "Usado no cadastro" : "Aplicado pelo console", dataHora(u.em)].filter(Boolean).join(" · ")}</small>
                        <span>{u.descricao}{u.desconto ? ` (${brl(Number(u.desconto))} por mês)` : ""}{u.fim ? `, até ${dia(u.fim)}` : ""}</span>
                        {u.vale_na_cobranca ? <small>Vale quando a cobrança começar.</small> : null}
                        {u.retirado_em ? <small>Benefício retirado em {data(u.retirado_em)}: {u.retirado_motivo}</small>
                          : <button className="btn sm danger" aria-label={`Retirar benefício de ${u.empresa}`} onClick={() => setRetirar(u)}>Retirar benefício</button>}
                      </li>
                    ))}
                  </ul>
                  {p.total > p.per_page ? (
                    <div className="pager">
                      <span className="grow num">Página {p.page} de {Math.ceil(p.total / p.per_page)}</span>
                      <button className="btn sm" disabled={p.page <= 1} onClick={() => setPagina(p.page - 1)}>Anterior</button>
                      <button className="btn sm" disabled={p.page * p.per_page >= p.total} onClick={() => setPagina(p.page + 1)}>Próxima</button>
                    </div>
                  ) : null}
                </>
              )}</Estado>
            </div>
          </div>
        ) : null}
      </Camada>
      {acao === "editar" && c ? <Formulario cupom={c} fechar={() => setAcao(null)} feito={(novo) => { setAcao(null); aoMudar(novo); }} /> : null}
      {estado("pausar", "Pausar cupom", "O cupom deixa de ser aceito até ser reativado. Os benefícios já concedidos são mantidos.", "Pausar cupom", "Cupom pausado")}
      {estado("reativar", "Reativar cupom", "O cupom volta a ser aceito, dentro da validade e do limite de usos.", "Reativar cupom", "Cupom reativado")}
      {estado("encerrar", "Encerrar cupom", "O cupom não poderá ser reativado. Os benefícios já concedidos são mantidos.", "Encerrar cupom", "Cupom encerrado")}
      {acao === "prorrogar" && c ? <Prorrogar cupom={c} fechar={() => setAcao(null)} feito={(novo) => mudou(novo, "Validade prorrogada")} /> : null}
      {acao === "excluir" && c ? (
        <ModalMotivo id="m-cp-excluir" titulo="Excluir cupom" texto={`O cupom ${c.codigo} nunca foi usado e será excluído.`} botao="Excluir cupom" perigo fechar={() => setAcao(null)}
          aoConfirmar={async (motivo) => { await post(`/plataforma/cupons/${c.id}/excluir`, { motivo, versao: c.versao }); setAcao(null); toast("Cupom excluído"); aoMudar(null); }} />
      ) : null}
      {acao === "aplicar" && c ? <Aplicar cupom={c} fechar={() => setAcao(null)} feito={(novo) => { setPagina(1); mudou(novo, "Cupom aplicado à empresa"); }} /> : null}
      {retirar && c ? (
        <ModalMotivo id="m-cp-retirar" titulo="Retirar benefício" texto={`O benefício do cupom ${c.codigo} será retirado de ${retirar.empresa}. O uso continua contado.`} botao="Retirar benefício" perigo fechar={() => setRetirar(null)}
          aoConfirmar={async (motivo) => {
            const r = await post<Retirada>(`/plataforma/cupons/usos/${retirar.id}/retirar`, { motivo });
            setRetirar(null);
            toast(r.situacao_restaurada ? "Benefício retirado" : "Benefício retirado. A empresa foi alterada depois do cupom: confira o plano e o período de teste em Empresas.");
            lista.recarregar();
            aoMudar(c); // números do alto e lista
          }} />
      ) : null}
    </>
  );
}

function Prorrogar({ cupom, fechar, feito }: { cupom: Cupom; fechar: () => void; feito: (c: Cupom) => void }) {
  const [ate, setAte] = useState(cupom.valido_ate ?? "");
  const [erro, setErro] = useState("");
  return (
    <ModalMotivo id="m-cp-prorrogar" titulo="Prorrogar validade" botao="Prorrogar validade" fechar={fechar} valido={!!ate && ate > (cupom.valido_ate ?? "")}
      aoInvalidar={() => { setErro("Informe uma data posterior à validade atual."); focar("cp-prorrogar"); }}
      campos={(
        <Campo id="cp-prorrogar" rotulo="Novo fim da validade" erro={erro}>
          <input {...aria("cp-prorrogar", erro)} name="valido_ate" className="in" type="date" value={ate} onChange={(e) => { setAte(e.target.value); setErro(""); }} />
        </Campo>
      )}
      aoConfirmar={async (motivo) => {
        try {
          feito(await post<Cupom>(`/plataforma/cupons/${cupom.id}/prorrogar`, { valido_ate: ate, motivo, versao: cupom.versao }));
        } catch (x) {
          const m = errosDaApi(x).valido_ate;
          if (m) { setErro(m); focar("cp-prorrogar"); }
          throw x;
        }
      }} />
  );
}

function Aplicar({ cupom, fechar, feito }: { cupom: Cupom; fechar: () => void; feito: (c: Cupom) => void }) {
  const [q, setQ] = useState("");
  const busca = useDebounce(q, 300);
  const [empresa, setEmpresa] = useState<{ id: string; nome: string } | null>(null);
  const [codigo, setCodigo] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const campoCodigo = useRef<HTMLInputElement>(null);
  const lista = useCarga(() => get<EmpresasPagina>("/plataforma/empresas?" + new URLSearchParams({ q: busca, por_pagina: "8", ordem: "criada_em", desc: "true" })), [busca]);
  const liberacao = cupom.tipo === "liberacao";
  const apontar = (e: Record<string, string>) => {
    setErros(e);
    if (e.empresa_id) focar("cp-empresa");
    else if (e.codigo_autenticador) requestAnimationFrame(() => campoCodigo.current?.focus());
  };
  return (
    <ModalMotivo id="m-cp-aplicar" titulo="Aplicar cupom a uma empresa" texto={`${cupom.codigo}: ${cupom.descricao}.`} botao="Aplicar cupom" fechar={fechar}
      valido={!!empresa && (!liberacao || codigo.length === 6)}
      aoInvalidar={() => apontar({ ...(empresa ? {} : { empresa_id: "Selecione a empresa." }), ...(liberacao && codigo.length !== 6 ? { codigo_autenticador: "Informe o código de 6 dígitos do aplicativo autenticador." } : {}) })}
      campos={(
        <div className="cupom-form">
          <Campo id="cp-empresa" rotulo="Empresa" erro={erros.empresa_id}>
            <input {...aria("cp-empresa", erros.empresa_id)} name="empresa" className="in" type="search" placeholder="Buscar por razão social ou CNPJ…" autoComplete="off" value={q} onChange={(e) => setQ(e.target.value)} />
          </Campo>
          <div className="cupom-empresas" role="radiogroup" aria-label="Empresas encontradas">
            {lista.dados?.itens.map((e) => (
              <label key={e.id} className="cupom-marca">
                <input type="radio" name="cp-empresa" checked={empresa?.id === e.id} onChange={() => { setEmpresa({ id: e.id, nome: e.razao_social || e.nome }); setErros({}); }} />
                <span>{e.razao_social || e.nome}{e.cnpj ? ` · ${cnpj(e.cnpj)}` : ""}</span>
              </label>
            ))}
          </div>
          {lista.dados && lista.dados.itens.length === 0 ? <p className="hint">Nenhuma empresa encontrada.</p> : null}
          {lista.erro ? <ErroCaixa erro={lista.erro} tentar={lista.recarregar} /> : null}
          {empresa ? <p className="hint">Empresa selecionada: {empresa.nome}</p> : null}
          {liberacao ? <p className="cupom-aviso">{avisoLiberacao(cupom.sem_prazo)}</p> : null}
          {NA_COBRANCA.includes(cupom.tipo) ? <p className="hint">{AVISO_COBRANCA}</p> : null}
          {liberacao ? (
            <Campo id="cp-aplicar-codigo" rotulo="Código do aplicativo autenticador" erro={erros.codigo_autenticador}>
              <input {...aria("cp-aplicar-codigo", erros.codigo_autenticador)} ref={campoCodigo} name="codigo_autenticador" className="in" inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={codigo}
                onChange={(e) => setCodigo(e.target.value.replace(/\D/g, ""))} />
            </Campo>
          ) : null}
        </div>
      )}
      aoConfirmar={async (motivo) => {
        try {
          feito(await post<Cupom>(`/plataforma/cupons/${cupom.id}/aplicar`, { empresa_id: empresa!.id, motivo, codigo_autenticador: liberacao ? codigo : "" }));
        } catch (x) {
          apontar(errosDaApi(x));
          throw x;
        }
      }} />
  );
}
