// CEL-09B: gerar etiquetas no celular. A busca, as quantidades, o modelo e a impressão são os do computador; aqui o topo,
// a linha de produto com «Quantidade» e o «Imprimir» no pé.
import { Printer, Question } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import { brl, dataBR } from "../../../lib/format";
import { qtd } from "../../../lib/numeros";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Empty, Spinner } from "../../../ui/ui";
import { DestaqueNaLista } from "../../../ui/Sugestao";
import { ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { AvisosDasEtiquetas, codigoNaEtiqueta, EmbalagemDaEtiqueta, FiltrosEtiquetas, PeDasEtiquetas, QuantidadeDaEtiqueta, useGerarEtiquetas } from "../Etiquetas";
import TelaItensCel from "./TelaItensCel";

export default function GerarEtiquetasCelular({ abas, irModelos, aoAjuda }: { abas: ReactNode; irModelos: () => void; aoAjuda: () => void }) {
  const st = useGerarEtiquetas();
  const { total, lista, qq, qtds } = st;
  const itens = lista.data?.items ?? [];
  const estado = estadoDaLista(lista, !itens.length);
  return (
    <TelaItensCel
      nome="etiquetas"
      titulo="Etiquetas de produtos"
      abas={abas}
      acoes={[{ rotulo: "Funcionamento", icone: Question, abre: "dialog", aoTocar: aoAjuda }]}
      rodape={
        st.podeImp ? (
          <RodapeTarefa acao={{ id: "imprimir", rotulo: total ? `Imprimir ${total} etiqueta${total > 1 ? "s" : ""}` : "Imprimir etiquetas", icone: Printer, aoTocar: () => void st.imprimir(), desabilitado: !total, testid: "imprimir-etiquetas" }} />
        ) : undefined
      }
    >
      <div className="pr-filtros">
        <FiltrosEtiquetas st={st} />
      </div>
      <AvisosDasEtiquetas st={st} irModelos={irModelos} />
      {lista.isLoading && <Spinner />}
      {estado === "erro" && <ErroCarregar q={lista} oque="os produtos" />}
      {estado === "vazio" && <Empty title="Nenhum produto encontrado" />}
      {itens.length > 0 && (
        <ul className="pr-lista" aria-label="Gerar etiquetas">
          {itens.map((i) => (
            <LinhaProduto
              key={i.id}
              foto={i.foto_id}
              nome={<DestaqueNaLista texto={i.nome} q={qq} />}
              secundaria={juntar(i.codigo && <DestaqueNaLista texto={i.codigo} q={qq} />, codigoNaEtiqueta(st, i))}
              colunas={[
                { titulo: "Preço", valor: brl(i.valor) },
                // quantidade-br:ok coluna só de leitura, não é campo editável
                { titulo: "Estoque", valor: qtd(i.estoque) },
                { titulo: "Cadastrado em", valor: dataBR(i.criado_em) },
              ]}
              controle={
                <label className={`pr-qtd ${qtds[i.id] ? "sel" : ""}`}>
                  <span>Quantidade</span>
                  <QuantidadeDaEtiqueta st={st} item={i} />
                </label>
              }
            >
              <EmbalagemDaEtiqueta st={st} item={i} />
            </LinhaProduto>
          ))}
        </ul>
      )}
      <PeDasEtiquetas st={st} />
    </TelaItensCel>
  );
}
