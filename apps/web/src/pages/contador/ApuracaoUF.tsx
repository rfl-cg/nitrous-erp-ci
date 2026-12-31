// SPED-55: guias por UF (E250 e E316), inscrição de substituto, saldos anteriores e ajustes (E220 e E311) da apuração da ST e do
// DIFAL na EFD ICMS/IPI. Só aparece na loja com «Apurar DIFAL e ST» ligada. As UFs com movimento vêm da última checagem.
import { useState } from "react";
import { brl, contagem } from "../../lib/format";
import { UFS } from "../../lib/uf";
import { Field, Input, Select } from "../../ui/ui";

type CampoTexto = "ie_st" | "st_cod_receita" | "st_vencimento" | "difal_cod_receita" | "difal_vencimento" | "fcp_cod_receita" | "fcp_vencimento" | "saldo_credor_st" | "saldo_credor_difal" | "saldo_credor_fcp";
export type CamposUF = Partial<Record<CampoTexto, string>> & { remover_ie_st?: boolean };
export type Ajuste = { codigo: string; descricao: string; valor: string; chave: string };
export type DadosUF = { ufs: Record<string, CamposUF>; ajustes: Ajuste[] };
export const semDadosUF: DadosUF = { ufs: {}, ajustes: [] };

/** O que vai no pedido: só as UFs com algum campo preenchido e os ajustes com código. */
export function corpoDaApuracao(d: DadosUF) {
  return {
    ufs: Object.entries(d.ufs).filter(([, c]) => Object.values(c).some((v) => (typeof v === "string" ? v.trim() : v))).map(([uf, c]) => ({ uf, ...c })),
    ajustes: d.ajustes.filter((a) => a.codigo.trim()).map((a) => ({
      codigo: a.codigo.trim(), descricao: a.descricao, valor: a.valor, ...(a.chave.trim() ? { documentos: [{ chave: a.chave.trim(), valor: a.valor }] } : {}),
    })),
  };
}

/** Ajuste com algo digitado e sem código não some calado: a tela pede o código. */
export function erroDaApuracao(d: DadosUF) {
  const i = d.ajustes.findIndex((a) => !a.codigo.trim() && [a.descricao, a.valor, a.chave].some((v) => v.trim()));
  return i < 0 ? "" : `Informe o código do ajuste ${i + 1} ou remova-o.`;
}

type ResumoUF = { uf: string; iest?: string; st_recolher: string; st_saldo: string; difal_recolher: string; difal_saldo: string; fcp_recolher: string; fcp_saldo: string };

const resumoStyle = { minHeight: 44, display: "flex", alignItems: "center" } as const;
const grupo = { border: "1px solid var(--border)", borderRadius: "var(--radius)", padding: 12, margin: 0, minWidth: 0, display: "grid", gap: 10 } as const;

export default function ApuracaoUF({ dados, onChange, resultado }: { dados: DadosUF; onChange: (d: DadosUF) => void; resultado?: ResumoUF[] }) {
  const [nova, setNova] = useState("");
  const calculadas = new Map((resultado ?? []).map((r) => [r.uf, r]));
  const ufs = [...new Set([...calculadas.keys(), ...Object.keys(dados.ufs)])].sort();
  const mudar = (uf: string, c: CamposUF) => onChange({ ...dados, ufs: { ...dados.ufs, [uf]: { ...dados.ufs[uf], ...c } } });
  const campo = (uf: string, k: CampoTexto, rotulo: string, extra: { type?: "date"; kind?: "moeda"; maxLength?: number; disabled?: boolean } = {}) => (
    <Field label={rotulo}>
      <Input {...extra} aria-label={`${rotulo} (${uf})`} value={dados.ufs[uf]?.[k] ?? ""} onChange={(e) => mudar(uf, { [k]: e.target.value })} />
    </Field>
  );
  const ajuste = (i: number, k: keyof Ajuste, v: string) => onChange({ ...dados, ajustes: dados.ajustes.map((a, j) => (j === i ? { ...a, [k]: v } : a)) });
  return (
    <div data-testid="apuracao-uf" style={{ display: "grid", gap: 10, minWidth: 0 }}>
      <b>Apuração da ST e do DIFAL (E200 e E300)</b>
      <p className="muted">Confira antes de gerar: as UFs com movimento aparecem aqui. Se os campos estiverem vazios, a inscrição de substituto é obtida do SPED anterior gerado aqui e o saldo credor apenas do SPED do mês anterior sem pendências; sem ele, informe (0 se não houver).</p>
      {ufs.map((uf) => {
        const r = calculadas.get(uf);
        return (
          <fieldset key={uf} style={grupo} data-testid={`apuracao-${uf}`}>
            <legend>{uf}</legend>
            {r && <small>A recolher: ICMS-ST {brl(r.st_recolher)} · DIFAL {brl(r.difal_recolher)} · FCP {brl(r.fcp_recolher)}. Saldo credor a transportar: ST {brl(r.st_saldo)} · DIFAL {brl(r.difal_saldo)} · FCP {brl(r.fcp_saldo)}.</small>}
            <div className="ctd-form">
              {campo(uf, "difal_cod_receita", "COD_REC do DIFAL")}
              {campo(uf, "difal_vencimento", "Vencimento do DIFAL", { type: "date" })}
              {campo(uf, "fcp_cod_receita", "COD_REC do FCP")}
              {campo(uf, "fcp_vencimento", "Vencimento do FCP", { type: "date" })}
              {campo(uf, "st_cod_receita", "COD_REC da ST")}
              {campo(uf, "st_vencimento", "Vencimento da ST", { type: "date" })}
            </div>
            <details>
              <summary style={resumoStyle}>Inscrição de substituto e saldos anteriores</summary>
              <div className="ctd-form">
                {campo(uf, "ie_st", "Inscrição estadual de substituto", { maxLength: 18, disabled: dados.ufs[uf]?.remover_ie_st })}
                {campo(uf, "saldo_credor_st", "Saldo credor anterior da ST (R$)", { kind: "moeda" })}
                {campo(uf, "saldo_credor_difal", "Saldo credor anterior do DIFAL (R$)", { kind: "moeda" })}
                {campo(uf, "saldo_credor_fcp", "Saldo credor anterior do FCP (R$)", { kind: "moeda" })}
              </div>
              <label style={{ display: "flex", gap: 10, alignItems: "center", minHeight: 44 }}>
                <input type="checkbox" checked={dados.ufs[uf]?.remover_ie_st ?? false} onChange={(e) => mudar(uf, { remover_ie_st: e.target.checked, ...(e.target.checked ? { ie_st: "" } : {}) })} style={{ width: 22, height: 22 }} />
                A inscrição de substituto em {uf} acabou
              </label>
            </details>
          </fieldset>
        );
      })}
      <div className="ctd-acoes" style={{ alignItems: "flex-end" }}>
        <Field label="Outra UF"><Select value={nova} onChange={(e) => setNova(e.target.value)} placeholder="Selecione" options={UFS.filter((u) => !ufs.includes(u)).map((u) => ({ value: u, label: u }))} /></Field>
        <button type="button" className="btn" disabled={!nova} onClick={() => { onChange({ ...dados, ufs: { ...dados.ufs, [nova]: {} } }); setNova(""); }}>Adicionar UF</button>
      </div>
      <details>
        <summary style={resumoStyle}>Ajustes da apuração (E220 e E311){dados.ajustes.length ? `: ${contagem(dados.ajustes.length, "ajuste", "ajustes")}` : ""}</summary>
        <p className="muted">Código da Tabela 5.1.1: UF, 1 (ST), 2 (DIFAL) ou 3 (FCP), tipo e 4 dígitos. Ex.: SP249999 é uma dedução do DIFAL de São Paulo.</p>
        {dados.ajustes.map((a, i) => (
          <fieldset key={i} style={{ ...grupo, marginBottom: 10 }}>
            <legend>Ajuste {i + 1}</legend>
            <div className="ctd-form">
              <Field label="Código do ajuste"><Input value={a.codigo} maxLength={8} autoCapitalize="characters" onChange={(e) => ajuste(i, "codigo", e.target.value.toUpperCase())} /></Field>
              <Field label="Descrição"><Input value={a.descricao} maxLength={255} onChange={(e) => ajuste(i, "descricao", e.target.value)} /></Field>
              <Field label="Valor (R$)"><Input kind="moeda" value={a.valor} onChange={(e) => ajuste(i, "valor", e.target.value)} /></Field>
              <Field label="Chave da nota (opcional)"><Input value={a.chave} maxLength={44} inputMode="numeric" onChange={(e) => ajuste(i, "chave", e.target.value)} /></Field>
            </div>
            <div className="ctd-acoes"><button type="button" className="btn" onClick={() => onChange({ ...dados, ajustes: dados.ajustes.filter((_, j) => j !== i) })}>Remover ajuste {i + 1}</button></div>
          </fieldset>
        ))}
        <button type="button" className="btn" onClick={() => onChange({ ...dados, ajustes: [...dados.ajustes, { codigo: "", descricao: "", valor: "", chave: "" }] })}>Adicionar ajuste</button>
      </details>
    </div>
  );
}
