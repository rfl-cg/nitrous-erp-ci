import { CalendarBlank } from "@phosphor-icons/react";
import { hojeISO } from "../../lib/datas";
import { mesComTeto } from "../../lib/mes-com-teto";
import { SelectBusca } from "../../ui/SelectBusca";

type Filtro = { de: string; ate: string; vendedor: string };

/**
 * Período e vendedor das barras de comissões (relatório e fechamento, DUP-261). Devolve os itens soltos: a barra
 * (`.toolbar`) é de cada tela, que põe o resto depois.
 */
export function FiltroPeriodoVendedor<T extends Filtro>({ valor, onChange, nome, testid, ateHoje, vendedores }: {
  valor: T;
  onChange: (v: T) => void;
  /** Começo do nome acessível das datas: «Comissões» dá «Comissões de» e «Comissões até». */
  nome: string;
  /** Prefixo dos `data-testid` das datas. */
  testid: string;
  /** Não aceita datas depois de hoje, nem nos atalhos. */
  ateHoje?: boolean;
  /** Sem a lista (quem só vê as próprias comissões), o campo de vendedor não aparece. */
  vendedores?: { id: string; nome: string }[];
}) {
  const max = ateHoje ? hojeISO() : undefined;
  // o teto dos atalhos é o do dia do clique, não o do último desenho (a tela pode ficar aberta de um dia para o outro)
  const mes = (deslocar: number) => onChange({ ...valor, ...mesComTeto(deslocar, ateHoje ? hojeISO() : undefined) });
  return (
    <>
      <CalendarBlank className="ic" aria-hidden />
      <input type="date" max={max} value={valor.de} onChange={(e) => onChange({ ...valor, de: e.target.value })} aria-label={`${nome} de`} data-testid={`${testid}-de`} />
      <input type="date" max={max} value={valor.ate} onChange={(e) => onChange({ ...valor, ate: e.target.value })} aria-label={`${nome} até`} data-testid={`${testid}-ate`} />
      <button className="btn ghost" onClick={() => mes(-1)}>
        Mês passado
      </button>
      <button className="btn ghost" onClick={() => mes(0)}>
        Este mês
      </button>
      {vendedores && (
        <SelectBusca
          value={valor.vendedor}
          onChange={(e) => onChange({ ...valor, vendedor: e.target.value })}
          placeholder="Todos os vendedores"
          options={vendedores.map((x) => ({ value: x.id, label: x.nome }))}
          aria-label="Vendedor"
          style={{ width: 200 }}
        />
      )}
    </>
  );
}
