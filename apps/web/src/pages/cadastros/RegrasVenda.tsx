import { ApiError, type Schemas } from "@nitrous/api-client";
import { msgCampos } from "../../lib/erro";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";
import { api } from "../../lib/session";
import { Field, Input, Switch, useToast } from "../../ui/ui";
import { useTabelas } from "../itens/comum";
import { OQUE } from "../../lib/nomes-apoio";
import { ErroCarregar, erroDoDetalhe, ErroOpcoes } from "../../ui/ErroCarregar";
import { useFormas } from "../../lib/listas-apoio";
import { digits } from "../../lib/format";
import { usePerguntaNoCelular } from "../secoesNoCelular";

type Regras = Schemas["RegrasVenda"];

/** REG-01: regras de venda por funcionário. Vazio = sem regra; o servidor impõe, o código de gerente libera. O teto de desconto fica no bloco acima. */
export function RegrasVendaBloco({ id, nome, podeEditar }: { id: string; nome: string; podeEditar: boolean }) {
  const toast = useToast();
  const pergunta = usePerguntaNoCelular();
  const qc = useQueryClient();
  const formas = useFormas();
  const tabelas = useTabelas();
  const atual = useQuery({ queryKey: ["funcionarios", "regras-venda", id], queryFn: () => api.call(api.client.GET("/funcionarios/{id}/regras-venda", { params: { path: { id } } })) });
  const [minimo, setMinimo] = useState("");
  const [travado, setTravado] = useState(false);
  const [parcelas, setParcelas] = useState("");
  const [fs, setFs] = useState<string[]>([]);
  const [ts, setTs] = useState<string[]>([]);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    const r = atual.data;
    if (!r) return;
    setMinimo(r.pedido_minimo ?? "");
    setTravado(r.preco_travado ?? false);
    setParcelas(r.max_parcelas ? String(r.max_parcelas) : "");
    setFs(r.formas);
    setTs(r.tabelas);
  }, [atual.data]);
  const alterna = (lista: string[], set: (v: string[]) => void, v: string) => set(lista.includes(v) ? lista.filter((x) => x !== v) : [...lista, v]);
  async function salvar() {
    if (!(await pergunta.perguntar("Alterar as regras de venda?", `Os novos limites valem para os pedidos lançados por ${nome || "esta pessoa"}.`, "Alterar regras"))) return;
    setSalvando(true);
    setErros({});
    const corpo: Regras = { pedido_minimo: minimo.trim() || null, preco_travado: travado, max_parcelas: parcelas.trim() ? Number(parcelas) : null, formas: fs, tabelas: ts };
    try {
      await api.call(api.client.PUT("/funcionarios/{id}/regras-venda", { params: { path: { id } }, body: corpo }));
      await qc.invalidateQueries({ queryKey: ["funcionarios", "regras-venda", id] });
      toast("Regras de venda salvas");
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        toast(msgCampos(err), "erro");
      } else throw err;
    } finally {
      setSalvando(false);
    }
  }
  const lista = (titulo: string, campo: string, itens: { id: string; nome: string }[] | undefined, marcados: string[], set: (v: string[]) => void, erroOpcoes: ReactNode) => (
    <Field como="grupo" label={titulo} error={erros[campo]} hint="Nenhuma selecionada = todas permitidas." span={2}>
      <div style={{ display: "flex", flexWrap: "wrap", gap: 8 }}>
        {(itens ?? []).map((i) => (
          <label key={i.id} className="chip" style={{ display: "inline-flex", alignItems: "center", gap: 8, minHeight: 44, padding: "0 12px" }}>
            <input type="checkbox" checked={marcados.includes(i.id)} onChange={() => alterna(marcados, set, i.id)} disabled={!podeEditar} />
            {i.nome}
          </label>
        ))}
      </div>
      {erroOpcoes}
    </Field>
  );
  return (
    <section className="fsec reveal" data-etapa="comissao" style={{ marginTop: 24 }}>
      <header>
        <h2>Regras de venda</h2>
        <p>Limites desta pessoa ao lançar pedidos. Campos vazios e opções desativadas = sem regra. O código de gerente autoriza, como no desconto.</p>
      </header>
      {/* sem isto a falha mostrava as regras vazias, e salvar apagaria as que existem (TD-ERRO-LISTAS-e) */}
      {erroDoDetalhe(atual) ? (
        <ErroCarregar q={atual} oque="as regras de venda" />
      ) : (<>
      <div className="fgrid g4">
        <Field label="Pedido mínimo (R$)" error={erros.pedido_minimo}>
          <Input className="num" value={minimo} onChange={(e) => setMinimo(e.target.value.replace(/[^\d,.]/g, ""))} inputMode="decimal" disabled={!podeEditar} />
        </Field>
        <Field label="Máximo de parcelas" error={erros.max_parcelas}>
          <Input className="num" value={parcelas} onChange={(e) => setParcelas(digits(e.target.value))} inputMode="numeric" disabled={!podeEditar} />
        </Field>
        <Field label="Preço bloqueado" hint="Não permite alterar o valor da tabela." span={2}>
          <Switch checked={travado} onChange={setTravado} label="Preço bloqueado" />
        </Field>
        {lista("Formas de pagamento permitidas", "formas", formas.data, fs, setFs, <ErroOpcoes q={formas} oque={OQUE.formas} />)}
        {lista("Tabelas de preço permitidas", "tabelas", tabelas.data, ts, setTs, <ErroOpcoes q={tabelas} oque={OQUE.tabelas} />)}
      </div>
      {podeEditar && (
        <div className="actions" style={{ marginTop: 12 }}>
          <button type="button" className="btn primary" style={{ minHeight: 44 }} onClick={salvar} aria-disabled={salvando} disabled={salvando}>
            Salvar regras de venda
          </button>
        </div>
      )}
      </>)}
      {pergunta.node}
    </section>
  );
}
