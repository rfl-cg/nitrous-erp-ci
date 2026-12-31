import { useRef, useState } from "react";
import { apiEmpresa } from "../lib/contador";
import { api } from "../lib/session";
import { baixarDoCliente, baixarUmaVez, type OpcoesBaixarArquivo } from "../lib/csv";
import { useToast } from "./ui";

export type OpcoesBaixar = Pick<OpcoesBaixarArquivo, "falha" | "sucesso" | "nomeArquivo"> & {
  /** Corpo JSON: a API recebe a chamada por POST (exportações que dependem de um filtro grande). */
  corpo?: unknown;
  /** Nome do arquivo quando a resposta da API não traz um (3º argumento de `api.download`). */
  nomePadrao?: string;
  /** Cabeçalhos a mais no pedido (o motivo da exportação). */
  cabecalhos?: Record<string, string>;
  /** Chamado com o erro antes do aviso padrão (a exportação abre o pedido de motivo ou de aprovação). */
  aoFalhar?: (e: unknown) => void;
};

export type ClienteBaixar = "api" | "apiEmpresa";
const CLIENTES = { api, apiEmpresa } as const;

/**
 * DUP-192: o único jeito de baixar um arquivo que vem pronto da API (`api.download`: xlsx, CSV, XML, PDF, retorno de
 * boleto) e salvá-lo. Mesmo núcleo do `useExportarCsv` (`exportarUmaVez`): ignora o segundo clique enquanto o anterior
 * roda, avisa «Preparando o arquivo…» depois de 1 s e mostra o erro em `toast`. `baixando` deixa o botão `disabled`.
 * Os textos de `sucesso` e `falha` são de cada tela. O núcleo, testado em node, é `baixarUmaVez` (`lib/csv`).
 * DUP-202: `cliente` escolhe a sessão que baixa: `api` (a da pessoa, o padrão) ou `apiEmpresa` (a empresa aberta pelo contador).
 */
export function useBaixarArquivo({ cliente = "api" }: { cliente?: ClienteBaixar } = {}) {
  const toast = useToast();
  const guarda = useRef({ emAndamento: false });
  const [baixando, setBaixando] = useState(false);
  const baixar = (caminho: string, { corpo, nomePadrao, cabecalhos, aoFalhar, ...textos }: OpcoesBaixar) =>
    baixarUmaVez(
      guarda.current,
      () =>
        baixarDoCliente(CLIENTES, cliente, caminho, { corpo, nomePadrao, cabecalhos }).catch((e: unknown) => {
          aoFalhar?.(e);
          throw e;
        }),
      { ...textos, aoMudar: setBaixando, avisar: toast },
    );
  return { baixar, baixando };
}
