import { Plus, Trash, Warning } from "@phosphor-icons/react";
import { useState, type ReactNode } from "react";
import type { Schemas } from "@nitrous/api-client";
import { digits } from "../../lib/format";
import { UFS } from "../../lib/uf";
import { useLinhasComId } from "../../lib/useLinhasComId";
import { CidadeInput } from "../../ui/CidadeInput";
import { CampoCFOP } from "../../ui/CodigosOficiais";
import { Field, Input, Select } from "../../ui/ui";
import type { Transporte } from "./comum";

/*
 * Grupos opcionais da NF-e (nota-55): veículo e reboques, retenção do ICMS do transporte e retenções de tributos federais.
 * Cada um é uma seção fechada; abre sozinha quando a nota já tem valor ou o servidor apontou um erro nela. Só aparece na NF-e e
 * com o recurso ligado pela empresa; desligado, uma nota que ainda tenha esses dados mostra o aviso e o botão de retirá-los.
 */

type Veiculo = Schemas["VeiculoNFe"];
type Retencao = Schemas["RetencaoICMSTransporte"];
export type RetencoesFederais = Schemas["RetencoesFederaisNFe"];
type Erros = Record<string, string>;

const MAX_REBOQUES = 5;
const UFS_VEICULO = [...UFS, "EX"].map((u) => ({ value: u, label: u }));
const veiculoVazio = (): Veiculo => ({ placa: "", uf: "", rntc: "" });
const retencaoVazia = (): Retencao => ({ servico: "", base: "", aliquota: "", cfop: "", codigo_municipio: "" });

export const temVeiculoOuRetencao = (t: Transporte, r?: RetencoesFederais) => !!(t.veiculo || t.reboques?.length || t.retencao_icms || (r && Object.values(r).some(Boolean)));
export const semVeiculoNemRetencao = (t: Transporte): Transporte => ({ ...t, veiculo: undefined, reboques: undefined, retencao_icms: undefined });

function Secao({ titulo, resumo, aberta, erro, children }: { titulo: string; resumo: string; aberta: boolean; erro: boolean; children: ReactNode }) {
  // enquanto a pessoa não abre nem fecha, segue o valor: a nota pode chegar depois de a seção já estar na tela
  const [aberto, setAberto] = useState<boolean>();
  return (
    <details className="ex-bloco" open={(aberto ?? aberta) || erro} onToggle={(e) => setAberto(e.currentTarget.open)}>
      <summary>
        <b>{titulo}</b> <small className="muted">{resumo}</small>
      </summary>
      {children}
    </details>
  );
}

const temErro = (erros: Erros, ...prefixos: string[]) => Object.keys(erros).some((k) => prefixos.some((p) => k === p || k.startsWith(p + ".") || k.startsWith(p + "[")));

function CamposVeiculo({ quem, prefixo, v, onChange, erros }: { quem: string; prefixo: string; v: Veiculo; onChange: (v: Veiculo) => void; erros: Erros }) {
  return (
    <div className="fgrid g4">
      <Field label="Placa" error={erros[`${prefixo}.placa`]}>
        <Input className="mono" value={v.placa} maxLength={10} autoCapitalize="characters" onChange={(e) => onChange({ ...v, placa: e.target.value.toUpperCase() })} aria-label={`Placa ${quem}`} />
      </Field>
      <Field label="UF da placa" error={erros[`${prefixo}.uf`]}>
        <Select value={v.uf} placeholder="UF" options={UFS_VEICULO} onChange={(e) => onChange({ ...v, uf: e.target.value })} aria-label={`Estado da placa ${quem}`} />
      </Field>
      <Field label="RNTC (ANTT)" span={2} error={erros[`${prefixo}.rntc`]}>
        <Input value={v.rntc ?? ""} maxLength={20} onChange={(e) => onChange({ ...v, rntc: e.target.value })} aria-label={`RNTC ${quem}`} />
      </Field>
    </div>
  );
}

/** Município do fato gerador: escolhe pelo nome (tabela do IBGE) ou digita o código. */
function MunicipioFatoGerador({ codigo, onChange }: { codigo: string; onChange: (codigo: string) => void }) {
  const [texto, setTexto] = useState("");
  return (
    <CidadeInput
      value={texto || codigo}
      aria-label="Município do fato gerador"
      aoTexto={(v) => {
        setTexto(v);
        const d = v.trim();
        onChange(/^\d{7}$/.test(d) ? d : "");
      }}
      aoEscolher={(m) => {
        setTexto(`${m.nome} / ${m.uf}`);
        onChange(m.codigo);
      }}
    />
  );
}

export function VeiculoERetencaoICMS({ transp, onChange, destino, erros }: { transp: Transporte; onChange: (t: Transporte) => void; /** idDest escolhido na nota; "2" é interestadual */ destino: string; erros: Erros }) {
  const ids = useLinhasComId();
  const reboques = transp.reboques ?? [];
  const r = transp.retencao_icms;
  const setR = (p: Partial<Retencao>) => onChange({ ...transp, retencao_icms: { ...(r ?? retencaoVazia()), ...p } });
  const e = (campo: string) => erros[`transporte.retencao_icms.${campo}`];
  const setReboque = (i: number, v: Veiculo) => onChange({ ...transp, reboques: reboques.map((x, j) => (j === i ? v : x)) });
  const resumoVeiculo = [transp.veiculo?.placa, reboques.length ? `${reboques.length} reboque(s)` : ""].filter(Boolean).join(" · ");
  return (
    <>
      {erros.transporte && <p className="err" role="alert">{erros.transporte}</p>}
      <Secao titulo="Veículo e reboques" resumo={resumoVeiculo || "opcional"} aberta={!!(transp.veiculo || reboques.length)} erro={temErro(erros, "transporte.veiculo", "transporte.reboques")}>
        {destino === "2" && <p className="muted">Em operação interestadual, a NF-e não inclui veículo nem reboque.</p>}
        {erros["transporte.veiculo"] && <p className="err">{erros["transporte.veiculo"]}</p>}
        {transp.veiculo ? (
          <>
            <CamposVeiculo quem="do veículo" prefixo="transporte.veiculo" v={transp.veiculo} onChange={(veiculo) => onChange({ ...transp, veiculo })} erros={erros} />
            <button type="button" className="btn ghost" onClick={() => onChange({ ...transp, veiculo: undefined })}>
              <Trash className="ic" /> Remover veículo
            </button>
          </>
        ) : (
          <button type="button" className="btn ghost" onClick={() => onChange({ ...transp, veiculo: veiculoVazio() })}>
            <Plus className="ic" /> Informar veículo
          </button>
        )}
        {reboques.map((v, i) => (
          <div key={ids.chave(i)}>
            <CamposVeiculo quem={`do reboque ${i + 1}`} prefixo={`transporte.reboques[${i}]`} v={v} onChange={(x) => setReboque(i, x)} erros={erros} />
            <button type="button" className="btn ghost" onClick={() => onChange({ ...transp, reboques: ids.remover(reboques, i) })}>
              <Trash className="ic" /> Remover reboque {i + 1}
            </button>
          </div>
        ))}
        {reboques.length < MAX_REBOQUES && (
          <button type="button" className="btn ghost" onClick={() => onChange({ ...transp, reboques: [...reboques, veiculoVazio()] })}>
            <Plus className="ic" /> Adicionar reboque
          </button>
        )}
      </Secao>
      <Secao titulo="Retenção do ICMS do transporte" resumo={r ? "informada" : "opcional"} aberta={!!r} erro={temErro(erros, "transporte.retencao_icms")}>
        {r ? (
          <>
            <div className="fgrid g4">
              <Field label="Valor do serviço (R$)" error={e("servico")}>
                <Input inputMode="decimal" value={r.servico} onChange={(ev) => setR({ servico: ev.target.value })} aria-label="Valor do serviço de transporte" />
              </Field>
              <Field label="Base de cálculo (R$)" error={e("base")}>
                <Input inputMode="decimal" value={r.base} onChange={(ev) => setR({ base: ev.target.value })} aria-label="Base de cálculo da retenção" />
              </Field>
              <Field label="Alíquota (%)" error={e("aliquota")}>
                <Input inputMode="decimal" value={r.aliquota} onChange={(ev) => setR({ aliquota: ev.target.value })} aria-label="Alíquota da retenção" />
              </Field>
              <Field label="ICMS retido" hint="Base vezes a alíquota, calculado ao salvar">
                <Input value={r.icms ?? ""} readOnly aria-label="ICMS retido" />
              </Field>
              <Field label="CFOP do transporte" error={e("cfop")} como="div">
                <CampoCFOP titulo="Buscar código de transporte na tabela" transporte onEscolher={(cfop) => setR({ cfop })}>
                  <Input value={r.cfop} maxLength={4} inputMode="numeric" onChange={(ev) => setR({ cfop: digits(ev.target.value) })} aria-label="CFOP do transporte" />
                </CampoCFOP>
              </Field>
              <Field label="Município do fato gerador" span={2} error={e("codigo_municipio")} hint={r.codigo_municipio ? `Código IBGE ${r.codigo_municipio}` : "Digite o nome e selecione na lista"} como="div">
                <MunicipioFatoGerador codigo={r.codigo_municipio} onChange={(codigo_municipio) => setR({ codigo_municipio })} />
              </Field>
            </div>
            <button type="button" className="btn ghost" onClick={() => onChange({ ...transp, retencao_icms: undefined })}>
              <Trash className="ic" /> Remover retenção do ICMS
            </button>
          </>
        ) : (
          <button type="button" className="btn ghost" onClick={() => onChange({ ...transp, retencao_icms: retencaoVazia() })}>
            <Plus className="ic" /> Informar retenção do ICMS
          </button>
        )}
      </Secao>
    </>
  );
}

const FEDERAIS: [keyof RetencoesFederais, string][] = [
  ["pis", "PIS retido (R$)"],
  ["cofins", "COFINS retida (R$)"],
  ["csll", "CSLL retida (R$)"],
  ["base_irrf", "Base do IRRF (R$)"],
  ["irrf", "IRRF retido (R$)"],
  ["base_previdencia", "Base da Previdência (R$)"],
  ["previdencia", "Previdência retida (R$)"],
];

export function RetencoesFederaisCampos({ valor, onChange, erros }: { valor?: RetencoesFederais; onChange: (v: RetencoesFederais | undefined) => void; erros: Erros }) {
  const preenchidas = FEDERAIS.filter(([k]) => valor?.[k]).length;
  return (
    <Secao titulo="Retenções federais" resumo={preenchidas ? `${preenchidas} valor(es)` : "opcional"} aberta={preenchidas > 0} erro={temErro(erros, "retencoes_federais")}>
      {erros.retencoes_federais && <p className="err">{erros.retencoes_federais}</p>}
      <div className="fgrid g4">
        {FEDERAIS.map(([k, rotulo]) => (
          <Field key={k} label={rotulo} error={erros[`retencoes_federais.${k}`]}>
            <Input
              inputMode="decimal"
              value={valor?.[k] ?? ""}
              aria-label={rotulo}
              onChange={(ev) => {
                const novo = { ...valor, [k]: ev.target.value };
                onChange(Object.values(novo).some(Boolean) ? novo : undefined);
              }}
            />
          </Field>
        ))}
      </div>
    </Secao>
  );
}

/** A nota tem esses dados, mas a empresa não tem o recurso ligado (ligaram e desligaram depois): sem isto não haveria como tirá-los. */
export function AvisoRecursoDesligado({ onRemover }: { onRemover: () => void }) {
  return (
    <div className="ex-endereco" role="alert">
      <Warning className="ic" />
      <span>Esta nota tem veículo ou retenções, e o recurso está desativado na empresa.</span>
      <button type="button" className="btn" onClick={onRemover}>
        Remover da nota
      </button>
    </div>
  );
}
