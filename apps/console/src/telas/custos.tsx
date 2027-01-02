import { useEffect, useState } from "react";
import { parseNum, parseNumOuZero } from "@nitrous/numeros";
import { decimalEditavel } from "../../../web/src/lib/numeros.ts";
import { msgErro, get, put } from "../api";
import { brl, bytes, num, pct, usd } from "../format";
import type { ConfigCustos } from "../tipos";
import { usePlanos } from "./planos";
import { RealinharPlano } from "./planos-dialogos";
import { desatualizado, useFocoDepois } from "./planos-form";
import type { CustosComContratos } from "./planos.tipos";
import { useAcesso } from "../acesso";
import { Barra, Camada, Card, Chip, Estado, Icone, Kpi, useCarga, useToast } from "../ui";

export function CustosTela() {
  const { dono } = useAcesso();
  const c = useCarga(() => get<CustosComContratos>("/plataforma/custos"), [], 300_000);
  const [editando, setEditando] = useState(false);
  return (
    <section className="scr" aria-labelledby="h-custos">
      <div className="page-head">
        <div><div className="eyebrow">Rentabilidade dos planos</div><h1 id="h-custos" tabIndex={-1}>Custos e margem</h1></div>
        {dono ? <div className="actions"><button className="btn" disabled={!c.dados} onClick={() => setEditando(true)}>Informar custos</button></div> : null}
      </div>
      <Estado c={c} linhas={6}>{(d) => (
        <>
          <Corpo d={d} recarregar={c.recarregar} />
          <Editor aberta={editando} cfg={d.config} versao={d.versao} planos={d.planos} recarregar={c.recarregar} fechar={() => setEditando(false)} salvo={() => { setEditando(false); c.recarregar(); }} />
        </>
      )}</Estado>
    </section>
  );
}

function Corpo({ d, recarregar }: { d: CustosComContratos; recarregar: () => void }) {
  const { dono } = useAcesso();
  const PLANO = usePlanos().nomes;
  const [realinhar, setRealinhar] = useState<string | null>(null);
  const focar = useFocoDepois();
  const antigos = d.planos.filter((p) => p.contratos_antigos > 0);
  const semPreco = antigos.reduce((a, p) => a + p.ativas_sem_preco, 0);
  const maxFixo = Math.max(1, ...d.config.fixos.map((f) => f.brl), d.ia_mes_brl);
  return (
    <>
      {d.alertas.length ? (
        <div className="grid"><Card classe="s12" plano>
          <ul className="list">{d.alertas.map((a, i) => (
            <li className="li" key={i}><span className={`ico ${a.nivel === "info" ? "info" : "warn"}`}><Icone nome="alert" tam={16} /></span><div className="mid"><b>{a.titulo}</b><span>{a.detalhe}</span></div></li>
          ))}</ul>
        </Card></div>
      ) : null}
      <div className="grid kpis">
        <Kpi rotulo={`Custo do mês (${d.mes})`} valor={brl(d.total_brl)} sub={`fixos ${brl(d.fixos_brl)} + uso ${brl(d.total_brl - d.fixos_brl)}`} />
        <Kpi rotulo="IA neste mês" valor={brl(d.ia_mes_brl)} sub={`${usd(d.ia_mes_usd)} · cotação ${decimalEditavel(d.config.usd_brl, 2)}`} />
        <Kpi rotulo="Receita das mensalidades" valor={brl(d.receita_brl)} sub="empresas ativas, preços informados" />
        <Kpi rotulo="Margem" valor={d.margem_pct != null ? pct(d.margem_pct, 1) : "—"} sub={d.margem_pct != null ? "receita menos custo estimado" : semPreco ? "há empresas com condições anteriores sem preço" : "informe os preços dos planos"} />
      </div>
      <div className="grid">
        <Card classe="s5" titulo="Custo mensal da plataforma" sub="informado manualmente; reais por mês">
          {d.config.fixos.map((f) => <Barra key={f.chave} rotulo={f.nome} v={f.brl} max={maxFixo} texto={brl(f.brl)} />)}
          <Barra rotulo="DeepSeek (uso real)" v={d.ia_mes_brl} max={maxFixo} texto={brl(d.ia_mes_brl)} cor="c3" />
          {d.config.fixos.length === 0 ? <p className="note">Nenhum custo informado.</p> : null}
          <p className="hint">Espaço: {brl(d.espaco_brl)} · mensagens: {brl(d.mensagens_brl)} (preços unitários informados).</p>
        </Card>
        <Card classe="s7" titulo="Margem por plano" sub="empresas ativas e pagantes" plano>
          <div className="tw stack"><table className="tbl-cards">
            <thead><tr><th>Plano</th><th className="r">Empresas</th><th className="r">Mensalidade</th><th className="r">Receita</th><th className="r">Custo estimado</th><th className="r">Margem</th></tr></thead>
            <tbody>{d.planos.map((p) => (
              <tr key={p.plano}>
                <td><b>{PLANO[p.plano] ?? p.plano}</b></td>
                <td data-l="Empresas" className="r num">{p.empresas_pagantes}</td>
                <td data-l="Mensalidade" className="r num">{p.preco_brl ? brl(p.preco_brl) : "—"}</td>
                <td data-l="Receita" className="r num">{brl(p.receita_brl)}</td>
                <td data-l="Custo estimado" className="r num">{brl(p.custo_brl)}</td>
                <td data-l="Margem" className="r num">{p.margem_pct != null ? <Chip tom={p.prejuizo ? "bad" : "ok"}>{pct(p.margem_pct, 1)}</Chip> : "—"}</td>
              </tr>
            ))}</tbody>
          </table></div>
          {antigos.length ? (
            <ul className="pl-afetadas" style={{ padding: "0 16px 8px", maxHeight: "none" }}>
              {antigos.map((p) => (
                <li key={p.plano}>
                  <b>{PLANO[p.plano] ?? p.plano}: {p.contratos_antigos === 1 ? "1 empresa mantém condições anteriores" : `${p.contratos_antigos} empresas mantêm condições anteriores`}</b>
                  {p.ativas_sem_preco ? (
                    <span>{p.ativas_sem_preco === 1 ? "1 empresa ativa não tem preço nessas condições e não entra na receita." : `${p.ativas_sem_preco} empresas ativas não têm preço nessas condições e não entram na receita.`}</span>
                  ) : <span>As empresas ativas entram na receita com o preço que contrataram.</span>}
                  <div style={{ marginTop: 6 }} hidden={!dono}><button className="btn sm" aria-label={`Aplicar condições atuais: ${PLANO[p.plano] ?? p.plano}`} onClick={() => setRealinhar(p.plano)}>Aplicar condições atuais</button></div>
                </li>
              ))}
            </ul>
          ) : null}
        </Card>
      </div>
      {realinhar ? <RealinharPlano codigo={realinhar} nome={PLANO[realinhar] ?? realinhar} fechar={() => setRealinhar(null)} feito={() => { focar("h-custos"); setRealinhar(null); recarregar(); }} /> : null}
      <Card titulo="Custo estimado por empresa" sub="as 25 de maior custo no mês" plano>
        <div className="tw stack"><table className="tbl-cards">
          <thead><tr><th>Empresa</th><th>Plano</th><th className="r">Infraestrutura</th><th className="r">Espaço</th><th className="r">IA</th><th className="r">Mensagens</th><th className="r">Total</th><th className="r">Margem</th></tr></thead>
          <tbody>{d.empresas.map((e) => (
            <tr key={e.empresa_id}>
              <td><b>{e.empresa}</b></td>
              <td data-l="Plano">{PLANO[e.plano] ?? e.plano}{e.situacao === "teste" ? " (teste)" : ""}</td>
              <td data-l="Infraestrutura" className="r num x">{brl(e.infra_brl)}</td>
              <td data-l="Espaço" className="r num x">{brl(e.espaco_brl)}<span className="sub">{bytes(e.espaco_bytes)}</span></td>
              <td data-l="IA" className="r num x">{brl(e.ia_brl)}</td>
              <td data-l="Mensagens" className="r num x">{brl(e.mensagens_brl)}<span className="sub">{num(e.mensagens)}</span></td>
              <td data-l="Total" className="r num"><b>{brl(e.total_brl)}</b></td>
              <td data-l="Margem" className="r num">{e.margem_pct != null ? pct(e.margem_pct, 1) : "—"}</td>
            </tr>
          ))}</tbody>
        </table></div>
      </Card>
      <p className="note">{d.nota} A infraestrutura fixa é dividida por igual entre as empresas ativas e em teste.</p>
    </>
  );
}

// os valores ficam como texto enquanto são digitados: «5,4» e «5.4» valem, e o campo não se apaga no meio do número
const editavel = (c: ConfigCustos) => ({
  fixos: c.fixos.map((f) => ({ ...f, brl: decimalEditavel(f.brl, 0) })),
  usd_brl: decimalEditavel(c.usd_brl, 0), gb_brl: decimalEditavel(c.gb_brl, 0), mensagem_brl: decimalEditavel(c.mensagem_brl, 0),
  planos_brl: Object.fromEntries(Object.entries(c.planos_brl).map(([p, v]) => [p, decimalEditavel(v, 0)])),
});
// «1.234,56» e «1234.56» são lidos; ponto depois da vírgula é recusado. Em valor em reais, «1.200» também é recusado: pode ser mil
// e duzentos ou um e vinte centavos, e gravar o outro valor em silêncio não é opção.
export function invalido(v: string, reais = true) {
  const t = v.trim().replace(/^R\$\s*/, "");
  if (!t) return false;
  const formato = /^(\d+(,\d*)?|\d{1,3}(\.\d{3})+,\d*|\d*\.\d*)$/.test(t);
  return !formato || (reais && /^[1-9]\d{0,2}(\.\d{3})+$/.test(t)) || !(parseNum(t) >= 0);
}

/** CON-69C: depois de um 409, leva os valores digitados para a versão atual. O que a pessoa não alterou passa a mostrar o valor gravado
 *  agora, para salvar não desfazer a outra alteração; `mudancas` descreve o que mudou. */
function sobreporNovaVersao(form: ReturnType<typeof editavel>, antes: ConfigCustos, agora: ConfigCustos, plano: (p: string) => string) {
  const mudancas: string[] = [];
  const juntar = (rotulo: string, texto: string, era = 0, atual = 0) => {
    const meu = parseNumOuZero(texto) !== era;
    if (atual !== era) mudancas.push(`${rotulo}: de ${decimalEditavel(era, 2)} para ${decimalEditavel(atual, 2)}${meu && parseNumOuZero(texto) !== atual ? `; ao salvar, vale o informado nesta janela (${texto})` : ""}`);
    return meu ? texto : decimalEditavel(atual, 0);
  };
  return {
    mudancas,
    form: {
      fixos: agora.fixos.map((f) => {
        const digitado = form.fixos.find((x) => x.chave === f.chave);
        return { ...f, brl: juntar(f.nome, digitado?.brl ?? "", antes.fixos.find((x) => x.chave === f.chave)?.brl, f.brl) };
      }),
      planos_brl: Object.fromEntries(Object.entries(agora.planos_brl).map(([p, v]) => [p, juntar(`Mensalidade do plano ${plano(p)}`, form.planos_brl[p] ?? "", antes.planos_brl[p], v)])),
      usd_brl: juntar("Dólar em reais", form.usd_brl, antes.usd_brl, agora.usd_brl),
      gb_brl: juntar("Espaço: R$ por GB por mês", form.gb_brl, antes.gb_brl, agora.gb_brl),
      mensagem_brl: juntar("R$ por mensagem de WhatsApp", form.mensagem_brl, antes.mensagem_brl, agora.mensagem_brl),
    },
  };
}

function Editor({ aberta, cfg, versao, planos, recarregar, fechar, salvo }: { aberta: boolean; cfg: ConfigCustos; versao: string; planos: CustosComContratos["planos"]; recarregar: () => void; fechar: () => void; salvo: () => void }) {
  const versoesDe = () => Object.fromEntries(planos.map((p) => [p.plano, p.atualizado_em]));
  const PLANO = usePlanos().nomes;
  const toast = useToast();
  const [form, setForm] = useState(() => editavel(cfg));
  // o que a janela mostrou ao abrir: só o preço alterado vai ao servidor, e a versão recusa a gravação de uma tela antiga
  const [base, setBase] = useState(() => ({ config: cfg, versao, planos: versoesDe() }));
  useEffect(() => {
    if (!aberta) return;
    setForm(editavel(cfg));
    setBase({ config: cfg, versao, planos: versoesDe() });
    setErro("");
    setMotivo("");
    setMudancas([]);
    setTentou(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só ao abrir: a atualização de fundo não apaga o que está sendo digitado
  }, [aberta]);
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const [mudancas, setMudancas] = useState<string[]>([]);
  const [ocupado, setOcupado] = useState(false);
  const [tentou, setTentou] = useState(false);
  const curto = motivo.trim().length < 10;
  async function salvar() {
    setTentou(true);
    setErro("");
    setMudancas([]);
    const incorreto = [...form.fixos.map((f) => f.brl), ...Object.values(form.planos_brl), form.gb_brl, form.mensagem_brl].some((v) => invalido(v)) || invalido(form.usd_brl, false);
    const focar = () => requestAnimationFrame(() => document.querySelector<HTMLElement>('[aria-labelledby="dr-custos"] [aria-invalid="true"]')?.focus());
    if (incorreto || curto) focar();
    if (incorreto) return setErro("Confira os valores marcados. Use vírgula nos centavos e escreva os milhares sem ponto ou com os centavos: 1200 ou 1.200,00.");
    if (curto) return;
    setOcupado(true);
    try {
      const planos_brl = Object.fromEntries(Object.entries(form.planos_brl).map(([p, v]) => [p, parseNumOuZero(v)] as const).filter(([p, v]) => v !== base.config.planos_brl[p]));
      const versoes_planos = Object.fromEntries(Object.keys(planos_brl).map((p) => [p, base.planos[p]]));
      const config = {
        fixos: form.fixos.map((f) => ({ ...f, brl: parseNumOuZero(f.brl) })),
        usd_brl: parseNumOuZero(form.usd_brl), gb_brl: parseNumOuZero(form.gb_brl), mensagem_brl: parseNumOuZero(form.mensagem_brl), planos_brl,
      };
      await put("/plataforma/custos", { config, versao: base.versao, versoes_planos, motivo: motivo.trim() });
      toast("Custos salvos");
      setMotivo("");
      salvo();
    } catch (e) {
      if (!desatualizado(e)) return setErro(msgErro(e, "Não foi possível salvar."));
      recarregar();
      try {
        const atual = await get<CustosComContratos>("/plataforma/custos");
        const junto = sobreporNovaVersao(form, base.config, atual.config, (p) => PLANO[p] ?? p);
        setForm(junto.form);
        setMudancas(junto.mudancas);
        setBase({ config: atual.config, versao: atual.versao, planos: Object.fromEntries(atual.planos.map((p) => [p.plano, p.atualizado_em])) });
        setErro("Os custos ou um plano foram alterados em outra janela e nada foi gravado. Confira os valores e salve outra vez para gravar sobre a versão atual.");
      } catch (x) {
        setErro(msgErro(x, "Os custos foram alterados em outra janela e não foi possível ler a versão atual. Salve outra vez."));
      }
    } finally {
      setOcupado(false);
    }
  }
  const campo = (rotulo: string, valor: string, set: (v: string) => void, chave: string, reais = true) => (
    <label className="field" key={chave}>{rotulo}
      <input className="in" inputMode="decimal" autoComplete="off" value={valor} aria-invalid={tentou && invalido(valor, reais) ? true : undefined}
        style={tentou && invalido(valor, reais) ? { borderColor: "var(--danger)" } : undefined} onChange={(e) => set(e.target.value)} />
    </label>
  );
  return (
    <Camada aberta={aberta} guardar fechar={fechar} tipo="drawer" rotuloId="dr-custos">
      <div className="dr-h">
        <div style={{ flex: 1 }}><h2 id="dr-custos" style={{ fontSize: 18, fontWeight: 600 }}>Informar custos</h2></div>
        <button className="icon-btn" data-cancelar onClick={fechar} aria-label="Fechar" data-foco><Icone nome="x" /></button>
      </div>
      <div className="dr-b">
        <div><h3>Custo mensal (R$)</h3>
          <div style={{ display: "grid", gap: 10 }}>
            {form.fixos.map((f, i) => campo(f.nome, f.brl, (v) => setForm({ ...form, fixos: form.fixos.map((x, k) => (k === i ? { ...x, brl: v } : x)) }), f.chave))}
          </div>
        </div>
        <div><h3>Preços e cotação</h3>
          <div style={{ display: "grid", gap: 10 }}>
            {Object.keys(form.planos_brl).map((p) => campo(`Mensalidade do plano ${PLANO[p] ?? p} (R$)`, form.planos_brl[p], (v) => setForm({ ...form, planos_brl: { ...form.planos_brl, [p]: v } }), p))}
            {campo("Dólar em reais (para a IA)", form.usd_brl, (v) => setForm({ ...form, usd_brl: v }), "usd", false)}
            {campo("Espaço: R$ por GB por mês", form.gb_brl, (v) => setForm({ ...form, gb_brl: v }), "gb")}
            {campo("R$ por mensagem de WhatsApp", form.mensagem_brl, (v) => setForm({ ...form, mensagem_brl: v }), "mensagem")}
          </div>
        </div>
        <div>
          <label className="field">Motivo (obrigatório, mín. 10 caracteres)
            <textarea className="ta" maxLength={300} aria-invalid={tentou && curto ? true : undefined} value={motivo} onChange={(e) => setMotivo(e.target.value)} placeholder="Ex.: atualização dos valores da fatura de dezembro" />
          </label>
          <div className="hint" style={tentou && curto ? { color: "var(--danger)" } : undefined}>{tentou && curto ? "Informe o motivo com pelo menos 10 caracteres." : "O registro de auditoria guarda os valores anteriores e os novos."}</div>
          {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
          {mudancas.length ? <ul className="pl-afetadas" aria-label="Valores alterados em outra janela">{mudancas.map((m) => <li key={m}>{m}</li>)}</ul> : null}
          <div className="foot" style={{ marginTop: 12, display: "flex", gap: 8, justifyContent: "flex-end" }}>
            <button className="btn" data-cancelar onClick={fechar}>Cancelar</button>
            <button className="btn primary" aria-busy={ocupado} disabled={ocupado} onClick={salvar}>Salvar custos</button>
          </div>
        </div>
      </div>
    </Camada>
  );
}
