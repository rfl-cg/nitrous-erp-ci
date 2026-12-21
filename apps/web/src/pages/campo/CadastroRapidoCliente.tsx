import type { Schemas } from "@nitrous/api-client";
import { useRef, useState } from "react";
import { escopoDe } from "../../lib/offline/armazem";
import { useRede } from "../../lib/offline/rede";
import { useMe } from "../../lib/session";
import { PessoaForm } from "../cadastros/PessoaForm";
import { dePessoa, type CadastroCliente, type ClienteCampo } from "./cliente";
import { enfileirarCliente } from "./fila-campo";

/**
 * Cadastro rápido: o passo a passo do cliente (E-01, com consulta de CNPJ e CEP) aberto por cima do pedido, sem trocar de rota.
 * Com sinal grava na hora e devolve o cliente novo. Sem sinal (VC-08) o mesmo passo a passo guarda o cadastro na fila de envio e
 * devolve um cliente provisório (id `tmp-…`, marcado como novo): o pedido já pode usá-lo, e o cadastro sobe antes do pedido.
 */
export const CadastroRapidoCliente: CadastroCliente = ({ aoCadastrar, aoFechar }) => {
  const { data: me } = useMe();
  const rede = useRede();
  const [semSinal] = useState(() => !rede.online); // quem abriu sem sinal segue sem sinal até salvar
  const provisorio = useRef<ClienteCampo | null>(null);
  if (!semSinal || !me) return <PessoaForm rota="clientes" embutido={{ aoSalvar: (p) => aoCadastrar(dePessoa(p)), aoFechar }} />;
  return (
    <PessoaForm
      rota="clientes"
      embutido={{
        aoFechar,
        aviso: "Cliente guardado: o cadastro sobe quando houver sinal.",
        salvar: async (body) => {
          provisorio.current = await enfileirarCliente(escopoDe(me), body);
          return { ...body, id: provisorio.current.id } as Schemas["Pessoa"];
        },
        aoSalvar: () => provisorio.current && aoCadastrar(provisorio.current),
      }}
    />
  );
};
