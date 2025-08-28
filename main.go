package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Função para normalizar o nome do arquivo
func sanitizeFilename(filename string) string {
	re := regexp.MustCompile(`[^a-zA-Z0-9_.-]`)
	filename = re.ReplaceAllString(filename, "_")
	filename = strings.ReplaceAll(filename, "__", "_")
	return filename
}
func runSpleeter(inputFile string, outputDir string) error {
	// Garantir que o diretório de saída não contenha subpastas com o nome da música
	// Crie uma pasta temporária diretamente no diretório output
	err := os.MkdirAll(outputDir, os.ModePerm)
	if err != nil {
		return fmt.Errorf("erro ao criar diretório de saída: %v", err)
	}

	// Agora use o comando Spleeter, mas garantindo que ele não crie subpastas com o nome da música
	cmd := exec.Command("docker", "run", "--rm",
		"--platform=linux/amd64",
		"-v", fmt.Sprintf("%s:/input", filepath.Dir(inputFile)), // Montar o diretório onde está o arquivo de entrada
		"-v", fmt.Sprintf("%s:/output", outputDir), // Diretório de saída
		"researchdeezer/spleeter",
		"separate",
		"-i", "/input/" + filepath.Base(inputFile), // Referência ao arquivo de entrada
		"-p", "spleeter:5stems",
		"-o", "/output/") // Output direto no diretório

	// Adicionar logs para ver a execução do comando
	fmt.Printf("Executando comando: %v\n", cmd.Args)

	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func getFilesInOutput(outputDir string) ([]os.DirEntry, error) {
	// Listar o conteúdo do diretório de saída
	files, err := os.ReadDir(outputDir)
	if err != nil {
		return nil, fmt.Errorf("erro ao ler diretório de saída: %v", err)
	}

	// Verificar se existe uma subpasta com o nome da música
	for _, file := range files {
		if file.IsDir() {
			// Se encontrar uma pasta (nome da música), entramos nela e retornamos os arquivos dentro dela
			subDirPath := filepath.Join(outputDir, file.Name())
			subFiles, err := os.ReadDir(subDirPath)
			if err != nil {
				return nil, fmt.Errorf("erro ao ler diretório da música: %v", err)
			}
			return subFiles, nil // Retorna os arquivos dentro da subpasta
		}
	}

	// Se não encontrar subpasta, retornar erro
	return nil, fmt.Errorf("nenhuma pasta de música encontrada no diretório de saída")
}

// Função para listar todos os arquivos .wav dentro de subpastas
func getWavFilesFromSubfolders(outputDir string) ([]string, error) {
	var wavFiles []string

	// Listar o conteúdo do diretório principal (output)
	files, err := os.ReadDir(outputDir)
	if err != nil {
		return nil, fmt.Errorf("erro ao ler diretório de saída: %v", err)
	}

	// Iterar sobre as pastas dentro de output
	for _, file := range files {
		if file.IsDir() {
			// Caminho completo para a subpasta da música
			subDirPath := filepath.Join(outputDir, file.Name())

			// Listar os arquivos dentro da subpasta
			subFiles, err := os.ReadDir(subDirPath)
			if err != nil {
				return nil, fmt.Errorf("erro ao ler subpasta %s: %v", subDirPath, err)
			}

			// Procurar arquivos .wav dentro da subpasta
			for _, subFile := range subFiles {
				if strings.ToLower(filepath.Ext(subFile.Name())) == ".wav" {
					// Adiciona o caminho completo do arquivo .wav na lista
					wavFilePath := filepath.Join(subDirPath, subFile.Name())
					wavFiles = append(wavFiles, wavFilePath)
				}
			}
		}
	}

	return wavFiles, nil
}

func handleAudioUpload(w http.ResponseWriter, r *http.Request) {
	// Definindo o limite do arquivo (50MB)
	r.ParseMultipartForm(50 << 20)

	// Obtendo o arquivo enviado
	file, header, err := r.FormFile("audio")
	if err != nil {
		http.Error(w, "Erro ao obter o arquivo", http.StatusBadRequest)
		return
	}
	defer file.Close()

	// Criar diretório temporário
	tempDir, err := os.Getwd()
	if err != nil {
		fmt.Println("Erro ao obter diretório:", err)
		return
	}
	sanitizedFilename := sanitizeFilename(header.Filename)
	inputFilePath := filepath.Join(tempDir, sanitizedFilename)

	// Criar arquivo temporário para salvar o arquivo enviado
	tempFile, err := os.Create(inputFilePath)
	if err != nil {
		http.Error(w, "Erro ao criar arquivo temporário", http.StatusInternalServerError)
		return
	}
	defer tempFile.Close()

	// Copiar o conteúdo do arquivo enviado para o arquivo temporário
	_, err = io.Copy(tempFile, file)
	if err != nil {
		http.Error(w, "Erro ao salvar o arquivo", http.StatusInternalServerError)
		return
	}

	// Criar diretório para saída
	outputDir := filepath.Join(tempDir, "output")
	err = os.MkdirAll(outputDir, os.ModePerm)
	if err != nil {
		http.Error(w, "Erro ao criar diretório de saída", http.StatusInternalServerError)
		return
	}
	fmt.Printf("Diretório de saída criado em: %s\n", outputDir)

	// Rodar o Spleeter (caso queira separar as faixas do áudio)
	err = runSpleeter(inputFilePath, outputDir)
	if err != nil {
		http.Error(w, "Erro ao executar o Spleeter", http.StatusInternalServerError)
		return
	}

	// // Obter os arquivos gerados dentro do diretório de saída (com subpastas)
	// files, err := getFilesInOutput(outputDir)
	// if err != nil {
	// 	http.Error(w, err.Error(), http.StatusInternalServerError)
	// 	return
	// }

	// Verificar se há arquivos .wav gerados
	wavFiles, err := getWavFilesFromSubfolders(outputDir)
	if err != nil {
		http.Error(w, fmt.Sprintf("Erro: %v", err), http.StatusInternalServerError)
		return
	}

	// Se não encontrar nenhum arquivo .wav, retornar erro
	if len(wavFiles) == 0 {
		http.Error(w, "Nenhum arquivo WAV encontrado", http.StatusNotFound)
		return
	}

	// Enviar os arquivos WAV encontrados
	for _, wavFilePath := range wavFiles {
		// Abrir o arquivo WAV
		wavFile, err := os.Open(wavFilePath)
		if err != nil {
			http.Error(w, "Erro ao abrir arquivo WAV", http.StatusInternalServerError)
			return
		}
		defer wavFile.Close()

		// Definir os cabeçalhos para o envio do arquivo WAV
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filepath.Base(wavFilePath)))

		// Enviar o conteúdo do arquivo WAV
		io.Copy(w, wavFile);
		return 
		// A cada envio de um arquivo, devemos esperar o cliente fazer o download antes de enviar o próximo.
		// Se você deseja enviar os arquivos em paralelo ou em um arquivo comprimido (como .zip), seria necessário um outro tipo de abordagem.
	}
}

func main() {
	// Configurar a rota de upload
	http.HandleFunc("/upload", handleAudioUpload)

	// Iniciar o servidor
	port := ":8080"
	fmt.Printf("Servidor rodando na porta %s\n", port)
	if err := http.ListenAndServe(port, nil); err != nil {
		fmt.Printf("Erro ao iniciar o servidor: %s\n", err)
	}
}

