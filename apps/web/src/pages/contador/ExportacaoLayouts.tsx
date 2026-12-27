import "./contador.css";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { apiEmpresa } from "../../lib/contador";
import { fmtDataHoraCurta, intervaloDoMes } from "../../lib/datas";
import { msgErro } from "../../lib/erro";
import { brl, digits } from "../../lib/format";
import { Aviso } from "../../ui/DuasEtapasPartes";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Field, Input, Select, Spinner, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";

// CON-07: exportação nos layouts do Domínio Sistemas e da Alterdata, com os códigos do contador (histórico padrão, filial,
// centros de custo e código reduzido das contas). Fica na aba Arquivos do portal.

const MSG_PADRAO = "Não foi possível concluir. Tente novamente.";
const msg = (e: unknown) => msgErro(e, MSG_PADRAO);

type Loja = { id: string; nome: string };
type ResumoMin = { empresa: string; escopos: string[]; lojas: Loja[]; geracoes: { id: string; tipo: string; nome_arquivo: string; gerado: boolean; criado_em: string; competencia: string; resumo: Record<string, unknown>; pendencias: { gravidade: string; codigo: string; texto: string }[] }[] };
type Layout = "dominio" | "alterdata" | "mapeamento";

const nomeLayout: Record<string, string> = { exportacao_dominio: "Domínio", exportacao_alterdata: "Alterdata", mapeamento_plano: "Mapeamento do plano" };

export function ExportacaoLayouts({ mes, resumo }: { mes: string; resumo: ResumoMin }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [erro, setErro] = useState("");
  const [layout, setLayout] = useState<Layout>("dominio");
  const [loja, setLoja] = useState("");
  const [inicio, setInicio] = useState("");
  const [fim, setFim] = useState("");
  const [aberto, setAberto] = useState(false);
  const { baixar, baixando } = useBaixarArquivo({ cliente: "apiEmpresa" });
  const { de: primeiroDia, ate: ultimoDia } = intervaloDoMes(0, `${mes}-01`);
  const dentroDoMes = (d: string) => d !== "" && d >= primeiroDia && d <= ultimoDia; // trocar de mês não deixa um dia do mês antigo seguir no pedido
  const podeGerar = resumo.escopos.includes("contab.arquivos.gerar");
  const podeConfig = podeGerar && resumo.escopos.includes("contab.financeiro.ver");
  const itens = resumo.geracoes.filter((g) => g.tipo in nomeLayout);
  const refazer = () => qc.invalidateQueries({ queryKey: ["contador-resumo"] });

  const { executar: gerar, ocupado: gerando } = useAcaoUnica(async () => {
    setErro("");
    try {
      const body = { competencia: mes, layout, ...(loja ? { loja_id: loja } : {}), ...(dentroDoMes(inicio) ? { inicio } : {}), ...(dentroDoMes(fim) ? { fim } : {}) };
      const g = await apiEmpresa.call(apiEmpresa.client.POST("/contador/exportacoes/layout", { body }));
      await refazer();
      toast(g.gerado ? "Exportação gerada." : "Há pendências: o arquivo não foi gerado.");
    } catch (e) { setErro(msg(e)); }
  });

  return (
    <section className="ctd-card" aria-label="Exportação para o sistema do contador" data-testid="exportacao-layouts">
      <h2>Exportação para o sistema do contador</h2>
      <p className="muted">Lançamentos do período no leiaute de importação do Domínio Sistemas (lançamentos em lote, TXT) ou da Alterdata (importação personalizada em texto), usando o de-para do plano de contas. O «Mapeamento» é o CSV do plano de contas com os códigos do contador.</p>
      {erro && <div className="ctd-erro" role="alert">{erro}</div>}
      {!podeGerar ? <Aviso tipo="warn">A empresa não liberou «Gerar arquivos».</Aviso> : (
        <>
          <div className="ctd-form">
            <Field label="Layout"><Select data-testid="layout-escolha" value={layout} onChange={(e) => setLayout(e.target.value as Layout)} options={[{ value: "dominio", label: "Domínio Sistemas (TXT)" }, { value: "alterdata", label: "Alterdata (TXT)" }, { value: "mapeamento", label: "Mapeamento do plano de contas (CSV)" }]} /></Field>
            {layout !== "mapeamento" && (
              <>
                <Field label="Loja"><Select value={loja} onChange={(e) => setLoja(e.target.value)} placeholder="Todas as lojas" options={resumo.lojas.map((l) => ({ value: l.id, label: l.nome }))} /></Field>
                <Field label="De"><Input type="date" value={inicio} min={primeiroDia} max={ultimoDia} onChange={(e) => setInicio(e.target.value)} /></Field>
                <Field label="Até"><Input type="date" value={fim} min={primeiroDia} max={ultimoDia} onChange={(e) => setFim(e.target.value)} /></Field>
              </>
            )}
          </div>
          <div className="ctd-acoes">
            <button className="btn primary" onClick={() => void gerar()} disabled={gerando} data-testid="gerar-layout">{gerando ? "Gerando…" : "Gerar arquivo"}</button>
            {podeConfig && <button className="btn" onClick={() => setAberto((a) => !a)} aria-expanded={aberto} data-testid="abrir-codigos">Códigos do contador</button>}
          </div>
          {aberto && podeConfig && <Codigos lojas={resumo.lojas} empresa={resumo.empresa} onErro={setErro} />}
        </>
      )}
      <ul className="ctd-lista">
        {itens.map((g) => {
          const bloq = g.pendencias.filter((p) => p.gravidade === "bloqueante");
          const avisos = g.pendencias.filter((p) => p.gravidade !== "bloqueante");
          return (
            <li key={g.id} data-testid="layout-item">
              <div>
                <b>{nomeLayout[g.tipo]} · {g.gerado ? g.nome_arquivo : "não gerado"}</b>
                <small>{String(g.resumo.lancamentos ?? g.resumo.linhas ?? 0)} {g.tipo === "mapeamento_plano" ? "linhas" : "lançamentos"}{g.resumo.total_debitos ? ` · débitos e créditos ${brl(g.resumo.total_debitos as string)}` : ""} · {fmtDataHoraCurta(g.criado_em)}</small>
                {bloq.map((p) => <small key={p.codigo} className="ctd-pendtxt bloqueante">{p.texto}</small>)}
                {avisos.map((p) => <small key={p.codigo} className="ctd-pendtxt">{p.texto}</small>)}
              </div>
              {g.gerado && <button className="btn" onClick={() => baixar(`/contador/arquivos/${g.id}/arquivo`, { falha: MSG_PADRAO })} disabled={baixando}>Baixar</button>}
            </li>
          );
        })}
        {itens.length === 0 && <li><div className="muted">Nenhum arquivo nestes layouts na competência.</div></li>}
      </ul>
    </section>
  );
}

type Cfg = { usuario: string; historicos: { pagar: number; receber: number; nota_saida: number; nota_entrada: number }; filiais: Record<string, number>; centros: Record<string, number>; reduzidos: Record<string, string> };

function Codigos({ lojas, empresa, onErro }: { lojas: Loja[]; empresa: string; onErro: (s: string) => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["contador-layout-config", empresa], retry: false, queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/exportacoes/config")) });
  const [cfg, setCfg] = useState<Cfg | null>(null);
  const { executar: salvar, ocupado: salvando } = useAcaoUnica(async (atual: Cfg) => {
    onErro("");
    try {
      await apiEmpresa.call(apiEmpresa.client.PUT("/contador/exportacoes/config", { body: atual }));
      setCfg(null);
      await qc.invalidateQueries({ queryKey: ["contador-layout-config"] });
      toast("Códigos salvos.");
    } catch (e) { onErro(msg(e)); }
  });
  if (estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} oque="os códigos do contador" />;
  if (!q.data) return <Spinner />;
  const atual = (cfg ?? q.data.config) as Cfg;
  const op = q.data.opcoes;
  const mudar = (f: (c: Cfg) => Cfg) => setCfg(f(structuredClone(atual)));
  const num = (v: string) => (v === "" ? 0 : Math.max(0, Math.min(999999999, parseInt(v, 10) || 0)));
  return (
    <div className="ctd-codigos" data-testid="codigos-contador">
      <AvisoAtualizar q={q} />
      <p className="muted">O Domínio e a Alterdata importam pelo código reduzido (numérico) da conta, pelo código do histórico padrão e pelo do centro de custos cadastrados neles. Deixe em branco o que o escritório não usa.</p>
      <div className="ctd-form">
        <Field label="Usuário (Domínio)"><Input maxLength={40} value={atual.usuario} onChange={(e) => mudar((c) => ({ ...c, usuario: e.target.value }))} /></Field>
        {(["pagar", "receber", "nota_saida", "nota_entrada"] as const).map((k) => (
          <Field key={k} label={`Histórico: ${({ pagar: "contas pagas", receber: "contas recebidas", nota_saida: "notas de saída", nota_entrada: "notas de entrada" })[k]}`}>
            <Input inputMode="numeric" value={atual.historicos[k] ? String(atual.historicos[k]) : ""} onChange={(e) => mudar((c) => { c.historicos[k] = num(e.target.value); return c; })} />
          </Field>
        ))}
      </div>
      {lojas.length > 1 && <fieldset><legend className="muted">Código da filial no Domínio (em branco = matriz)</legend>
        {lojas.map((l) => <Field key={l.id} label={l.nome}><Input inputMode="numeric" value={atual.filiais[l.id] ? String(atual.filiais[l.id]) : ""} onChange={(e) => mudar((c) => { const n = num(e.target.value); if (n) c.filiais[l.id] = n; else delete c.filiais[l.id]; return c; })} /></Field>)}
      </fieldset>}
      {op.centros.length > 0 && <fieldset><legend className="muted">Código do centro de custos no sistema do contador</legend>
        {op.centros.map((cc) => <Field key={cc.id} label={cc.nome}><Input inputMode="numeric" value={atual.centros[cc.id] ? String(atual.centros[cc.id]) : ""} onChange={(e) => mudar((c) => { const n = num(e.target.value); if (n) c.centros[cc.id] = n; else delete c.centros[cc.id]; return c; })} /></Field>)}
      </fieldset>}
      <fieldset><legend className="muted">Código reduzido das contas do de-para</legend>
        {op.contas.length === 0 && <p className="muted">Mapeie o plano de contas na aba «Plano de contas» primeiro.</p>}
        {op.contas.map((c) => (
          <Field key={c.cod_cta} label={`${c.cod_cta}${c.nome_cta ? ` · ${c.nome_cta}` : ""}`} hint={/^\d{1,9}$/.test(c.cod_cta) || atual.reduzidos[c.cod_cta] ? undefined : "Informe o código reduzido numérico"}>
            <Input inputMode="numeric" value={atual.reduzidos[c.cod_cta] ?? ""} placeholder={/^\d{1,9}$/.test(c.cod_cta) ? c.cod_cta : ""} onChange={(e) => mudar((x) => { const v = digits(e.target.value, 9); if (v) x.reduzidos[c.cod_cta] = v; else delete x.reduzidos[c.cod_cta]; return x; })} />
          </Field>
        ))}
      </fieldset>
      <div className="ctd-acoes"><button className="btn primary" onClick={() => void salvar(atual)} disabled={!cfg || salvando} data-testid="salvar-codigos">Salvar códigos</button></div>
    </div>
  );
}
