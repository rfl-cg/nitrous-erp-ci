# Certificados das autoridades certificadoras da ICP-Brasil

Arquivo original `ACcompactadox.zip` (Cadeia Completa, com certificados históricos), publicado pelo Instituto Nacional de Tecnologia da Informação. Consultado em 25/11/2026.

- [Página oficial do ITI](https://www.gov.br/iti/pt-br/assuntos/repositorio/certificados-das-acs-da-icp-brasil-arquivo-unico-compactado)
- [ZIP original](https://acraiz.icpbrasil.gov.br/credenciadas/CertificadosAC-ICP-Brasil/ACcompactadox.zip)
- SHA-256 do ZIP: `8e60e5264738a55051559d866b3b90f16f824dbb26dd08c8fef7889f20a6edd4`
- [SHA-512 publicado pelo ITI](https://acraiz.icpbrasil.gov.br/credenciadas/CertificadosAC-ICP-Brasil/hashsha512x.txt), conferido: `67171093686cc281ca17ba28cd6a36f3306f4f9c80562649233b75d4d354308515ffd151588f05e767e488a4c95570e470af2feb92389792349013ac48b7cc76`

Para atualizar, baixe a Cadeia Completa, confira o SHA-512 publicado e registre o novo SHA-256. Confira os nomes das raízes na carga da cadeia. Os demais certificados servem apenas como intermediários.

O ZIP é preservado integralmente. O X.509 do Go não lê os parâmetros explícitos Brainpool de `AC_MRE.crt`, `AC-MRE-V1.crt`, `ICP-Brasilv4.crt` e `ICP-Brasilv13.crt`. Uma cadeia que só possa ser verificada por esse caminho é sinalizada como não confiável pelo ERP.
