import { digits } from "../../../lib/format";
import { Field, Input, Select } from "../../../ui/ui";
import type { ObraServico } from "./comum";
import { useParteAuto } from "../../../lib/useParteAuto";

// Dados da obra (serviços de construção civil): a Sefin aceita o número da obra (CNO/CEI), o CIB do imóvel ou o endereço, um só.
type Forma = "cno" | "cib" | "endereco";
export type Obra = { forma: Forma; codigo_obra: string; cib: string; cep: string; logradouro: string; numero: string; complemento: string; bairro: string; inscricao_imobiliaria: string };

const FORMAS = [
  { value: "cno", label: "Número da obra (CNO ou CEI)" },
  { value: "cib", label: "CIB do imóvel" },
  { value: "endereco", label: "Endereço da obra" },
];

export const obraVazia = (o?: ObraServico): Obra => ({
  forma: o?.cib ? "cib" : o?.cep || o?.logradouro ? "endereco" : "cno",
  codigo_obra: o?.codigo_obra ?? "",
  cib: o?.cib ?? "",
  cep: o?.cep ?? "",
  logradouro: o?.logradouro ?? "",
  numero: o?.numero ?? "",
  complemento: o?.complemento ?? "",
  bairro: o?.bairro ?? "",
  inscricao_imobiliaria: o?.inscricao_imobiliaria ?? "",
});

// Só a forma escolhida vai ao servidor; tudo em branco = sem obra.
export function obraParaEnvio(o: Obra): ObraServico | undefined {
  const dados: ObraServico =
    o.forma === "cno" ? { codigo_obra: o.codigo_obra } : o.forma === "cib" ? { cib: o.cib } : { cep: digits(o.cep), logradouro: o.logradouro, numero: o.numero, complemento: o.complemento, bairro: o.bairro };
  dados.inscricao_imobiliaria = o.inscricao_imobiliaria;
  return Object.values(dados).some((v) => v) ? dados : undefined;
}

export const resumoObra = (o: ObraServico) =>
  [o.codigo_obra && `CNO/CEI ${o.codigo_obra}`, o.cib && `CIB ${o.cib}`, [o.logradouro, o.numero, o.complemento, o.bairro, o.cep].filter(Boolean).join(", "), o.inscricao_imobiliaria && `Inscrição imobiliária ${o.inscricao_imobiliaria}`]
    .filter(Boolean)
    .join(" · ");

export function ObraCampos({ obra, onChange, erro }: { obra: Obra; onChange: (o: Obra) => void; erro: (campo: string) => string | undefined }) {
  const set = (p: Partial<Obra>) => onChange({ ...obra, ...p });
  const auto = useParteAuto<Obra>(obra, set, { semCodigoMunicipio: true }); // CNPJ-62: o CEP traz a rua e o bairro sozinho
  return (
    <section className="fsec reveal" data-testid="nfse-obra">
      <header>
        <h2>Obra (construção civil)</h2>
        <p>Identifique a obra em que o serviço foi prestado.</p>
      </header>
      <div className="fgrid g4">
        <Field label="Identificar a obra por" span={2} error={erro("obra")}>
          <Select value={obra.forma} onChange={(ev) => set({ forma: ev.target.value as Forma })} options={FORMAS} aria-label="Identificar a obra por" />
        </Field>
        {obra.forma === "cno" && (
          <Field label="Número do CNO ou CEI" span={2} error={erro("obra.codigo_obra")}>
            <Input value={obra.codigo_obra} maxLength={30} onChange={(ev) => set({ codigo_obra: ev.target.value })} aria-label="Número do CNO ou CEI" />
          </Field>
        )}
        {obra.forma === "cib" && (
          <Field label="CIB" hint="8 caracteres" span={2} error={erro("obra.cib")}>
            <Input value={obra.cib} maxLength={8} onChange={(ev) => set({ cib: ev.target.value.toUpperCase() })} aria-label="CIB do imóvel" />
          </Field>
        )}
        {obra.forma === "endereco" && (
          <>
            <Field label="CEP" hint="Do município onde o serviço foi prestado" span={2} error={erro("obra.cep")}>
              <Input kind="cep" value={obra.cep} onChange={(ev) => (set({ cep: ev.target.value }), auto.digitarCEP(ev.target.value))} aria-label="CEP da obra" />
            </Field>
            <Field label="Logradouro" span={2} error={erro("obra.logradouro")}>
              <Input value={obra.logradouro} maxLength={255} onChange={(ev) => set({ logradouro: ev.target.value })} aria-label="Logradouro da obra" />
            </Field>
            <Field label="Número" error={erro("obra.numero")}>
              <Input value={obra.numero} maxLength={60} onChange={(ev) => set({ numero: ev.target.value })} aria-label="Número da obra no logradouro" />
            </Field>
            <Field label="Complemento">
              <Input value={obra.complemento} maxLength={156} onChange={(ev) => set({ complemento: ev.target.value })} aria-label="Complemento da obra" />
            </Field>
            <Field label="Bairro" span={2} error={erro("obra.bairro")}>
              <Input value={obra.bairro} maxLength={60} onChange={(ev) => set({ bairro: ev.target.value })} aria-label="Bairro da obra" />
            </Field>
          </>
        )}
        <Field label="Inscrição imobiliária" hint="Opcional" span={2}>
          <Input value={obra.inscricao_imobiliaria} maxLength={30} onChange={(ev) => set({ inscricao_imobiliaria: ev.target.value })} aria-label="Inscrição imobiliária da obra" />
        </Field>
      </div>
    </section>
  );
}
