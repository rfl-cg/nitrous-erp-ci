// Garantia no celular (CEL-08): busca por cliente ou nº da venda, linhas de produto paginadas e atalho «Abrir devolução».
import { MagnifyingGlass, ShieldCheck, X } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { digits, plural } from "../../../lib/format";
import { qtd } from "../../../lib/numeros";
import { useCan } from "../../../lib/session";
import { ListaCelular, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { DestaqueNaLista } from "../../../ui/Sugestao";
import { Button, Empty, Input } from "../../../ui/ui";
import { dataBRd } from "../comum";
import { SITUACAO_GARANTIA, useGarantiaConsulta } from "../garantia-regras";
import "./pos-venda-celular.css";

export function GarantiaCelular() {
  const can = useCan();
  const nav = useNavigate();
  const { q, setQ, busca, numero, setNumero, filtrou, lista, itens } = useGarantiaConsulta();
  const total = lista.data?.total ?? 0;

  return (
    <div className="c8-cel">
      <Tela nome="garantia" topo={<Topo titulo="Garantia" />}>
        <div className="c8-pilha">
          <div className="cel-busca" role="search">
            <MagnifyingGlass className="cel-busca-lupa" aria-hidden="true" />
            <input
              type="search"
              enterKeyHint="search"
              autoComplete="off"
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder="CPF/CNPJ, telefone ou nome do cliente"
              aria-label="Buscar cliente"
              data-testid="garantia-busca"
            />
            {q && (
              <button type="button" className="cel-topo-bt" aria-label="Limpar busca" onClick={() => setQ("")}>
                <X aria-hidden="true" />
              </button>
            )}
          </div>
          <Input
            className="num"
            inputMode="numeric"
            value={numero}
            onChange={(e) => setNumero(digits(e.target.value))}
            placeholder="Nº da venda"
            aria-label="Número da venda"
            data-testid="garantia-numero"
          />
        </div>

        {!filtrou ? (
          <Empty
            icon={<ShieldCheck className="ic" />}
            title="Consulte a garantia"
            text="Informe o cliente (CPF/CNPJ, telefone ou nome) ou o número da venda para consultar os itens em garantia."
          />
        ) : (
          <>
            {lista.data && total > 0 && (
              <TotalDaLista rotulo={`${itens.length} de ${total}`} valor={`${total} ${plural(total, "item", "itens")}`} />
            )}
            <ListaCelular
              consulta={lista}
              oque="as garantias"
              rotulo="Garantia"
              itens={itens}
              chave={(l) => `${l.pedido_id}-${l.item_id}-${l.numero}`}
              paginacao={lista}
              classeDaLista="lp-lista"
              vazio={
                <Empty
                  icon={<ShieldCheck className="ic" />}
                  title="Nenhum item encontrado"
                  text="Confira o cliente ou o número da venda."
                />
              }
              linha={(l) => {
                const tom = l.situacao === "em_garantia" ? "ok" : l.situacao === "vencida" ? "perigo" : "mudo";
                const prazo = l.garantia_ate
                  ? l.situacao === "vencida"
                    ? `Vencida em ${dataBRd(l.garantia_ate)}`
                    : `Até ${dataBRd(l.garantia_ate)}`
                  : SITUACAO_GARANTIA[l.situacao];
                const quantidadeTexto = qtd(l.quantidade);
                return (
                  <LinhaProduto
                    data-testid="linha-garantia"
                    data-situacao={l.situacao}
                    foto={l.foto_id}
                    nome={<DestaqueNaLista texto={l.nome} q={busca} />}
                    secundaria={juntar(
                      <Link to="/vendas/$id" params={{ id: l.pedido_id }} className="c8-link-inline">Venda nº {l.numero}</Link>,
                      dataBRd(l.data_venda),
                      l.cliente_nome ? <DestaqueNaLista texto={l.cliente_nome} q={busca} /> : "Consumidor",
                    )}
                    colunas={[
                      { titulo: "Quantidade", valor: quantidadeTexto },
                      { titulo: "Garantia", valor: prazo, tom },
                    ]}
                  >
                    {l.pode_devolver && can("vendas.devolucoes.criar") && (
                      <div className="c8-item-rodape" style={{ marginTop: 8 }}>
                        <Button
                          type="button"
                          className="cel-bt"
                          onClick={() => nav({ to: "/vendas/devolucoes/nova", search: { venda: l.numero } as never })}
                          data-testid="abrir-devolucao"
                        >
                          Abrir devolução
                        </Button>
                      </div>
                    )}
                  </LinhaProduto>
                );
              }}
            />
          </>
        )}
      </Tela>
    </div>
  );
}
