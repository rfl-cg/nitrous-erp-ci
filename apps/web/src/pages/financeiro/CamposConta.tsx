import { Field, Input, Select } from "../../ui/ui";
import { SelectBusca } from "../../ui/SelectBusca";

type Valores = { situacao: string; valorDe: string; valorAte: string; conta: string; centro: string; forma: string; nfe: string; nfse: string };
type Cadastro = { id: string; nome: string };

const opcoes = (itens: Cadastro[]) => itens.map((x) => ({ value: x.id, label: x.nome }));

/** «Plano de contas» da mesma busca; fica antes do cliente/entidade, por isso é um campo à parte. */
export function CampoPlanoConta<T extends { plano: string }>({ valor, onChange, contas }: {
  valor: T;
  onChange: (v: T) => void;
  contas: (Cadastro & { codigo: string })[];
}) {
  return (
    <Field label="Plano de contas">
      <SelectBusca value={valor.plano} onChange={(e) => onChange({ ...valor, plano: e.target.value })} placeholder="Todos" options={contas.map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))} />
    </Field>
  );
}

/**
 * Fim da «Busca avançada» de Boletos e de Contas a pagar/receber (DUP-261): de «Situação» a «NFS-e». Devolve os campos
 * soltos, para entrarem na grade (`.fgrid`) da tela.
 */
export function CamposConta<T extends Valores>({ valor, onChange, situacoes, contas, centros, formas, rotuloForma, nfse }: {
  valor: T;
  onChange: (v: T) => void;
  situacoes: { value: string; label: string }[];
  contas: Cadastro[];
  centros: Cadastro[];
  formas: Cadastro[];
  rotuloForma: string;
  /** Contas a pagar não filtra por NFS-e. */
  nfse: boolean;
}) {
  return (
    <>
      <Field label="Situação">
        <Select value={valor.situacao} onChange={(e) => onChange({ ...valor, situacao: e.target.value })} placeholder="Todas" options={situacoes} />
      </Field>
      <Field label="Valor de">
        <Input inputMode="decimal" value={valor.valorDe} onChange={(e) => onChange({ ...valor, valorDe: e.target.value })} />
      </Field>
      <Field label="Valor até">
        <Input inputMode="decimal" value={valor.valorAte} onChange={(e) => onChange({ ...valor, valorAte: e.target.value })} />
      </Field>
      <Field label="Conta bancária">
        <Select value={valor.conta} onChange={(e) => onChange({ ...valor, conta: e.target.value })} placeholder="Todas" options={opcoes(contas)} />
      </Field>
      <Field label="Centro de custo">
        <Select value={valor.centro} onChange={(e) => onChange({ ...valor, centro: e.target.value })} placeholder="Todos" options={opcoes(centros)} />
      </Field>
      <Field label={rotuloForma}>
        <Select value={valor.forma} onChange={(e) => onChange({ ...valor, forma: e.target.value })} placeholder="Todas" options={opcoes(formas)} />
      </Field>
      <Field label="NF-e">
        <Input value={valor.nfe} onChange={(e) => onChange({ ...valor, nfe: e.target.value })} />
      </Field>
      {nfse && (
        <Field label="NFS-e">
          <Input value={valor.nfse} onChange={(e) => onChange({ ...valor, nfse: e.target.value })} />
        </Field>
      )}
    </>
  );
}
