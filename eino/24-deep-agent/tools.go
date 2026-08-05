package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/adk/filesystem"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/google/uuid"
)

type workspacePaths struct {
	RootDir   string
	InputDir  string
	OutputDir string
}

// prepareWorkspace 为当前任务创建独立工作目录。
// 输入文件从 DEEP_AGENT_INPUT_DIR 复制到 UUID 目录的 input，最终产物保存在 output。
func prepareWorkspace() (*workspacePaths, error) {
	inputDir := os.Getenv("DEEP_AGENT_INPUT_DIR")
	if inputDir == "" {
		inputDir = "input"
	}
	inputDir, err := filepath.Abs(inputDir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(inputDir)
	if err != nil {
		return nil, fmt.Errorf("读取输入目录失败：%w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("输入路径不是目录：%s", inputDir)
	}

	workRoot := os.Getenv("DEEP_AGENT_WORK_DIR")
	if workRoot == "" {
		workRoot = "work"
	}
	workRoot, err = filepath.Abs(workRoot)
	if err != nil {
		return nil, err
	}
	relativeWorkRoot, err := filepath.Rel(inputDir, workRoot)
	if err != nil {
		return nil, err
	}
	if relativeWorkRoot == "." || (relativeWorkRoot != ".." && !strings.HasPrefix(relativeWorkRoot, ".."+string(os.PathSeparator))) {
		return nil, fmt.Errorf("工作目录不能位于输入目录内部：%s", workRoot)
	}

	rootDir := filepath.Join(workRoot, uuid.NewString())
	inputCopyDir := filepath.Join(rootDir, "input")
	outputDir := filepath.Join(rootDir, "output")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		return nil, err
	}
	// 课堂演示直接复制本地目录。生产环境应在上传层或 workspaceBackend 中限制
	// 文件数量、单文件大小、目录总大小和允许类型，再创建隔离的输入快照。
	if err := os.CopyFS(inputCopyDir, os.DirFS(inputDir)); err != nil {
		return nil, fmt.Errorf("复制输入文件失败：%w", err)
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return nil, err
	}

	workspace := &workspacePaths{
		RootDir:   rootDir,
		InputDir:  inputCopyDir,
		OutputDir: outputDir,
	}
	return workspace, nil
}

type fileInput struct {
	FilePath string `json:"file_path" jsonschema:"required" jsonschema_description:"当前任务 input 目录中的 CSV 文件名或绝对路径"`
}

type delayedOrder struct {
	OrderID   string  `json:"order_id"`
	UserID    string  `json:"user_id"`
	Amount    float64 `json:"amount"`
	DelayDays int     `json:"delay_days"`
}

type orderAnalysis struct {
	TotalOrders   int            `json:"total_orders"`
	DelayedOrders []delayedOrder `json:"delayed_orders"`
	DelayedAmount float64        `json:"delayed_amount"`
}

type policyInput struct {
	FilePath string `json:"file_path" jsonschema:"required" jsonschema_description:"当前任务 input 目录中的 Markdown 或文本文件名或绝对路径"`
	Question string `json:"question" jsonschema:"required" jsonschema_description:"需要查询的政策问题"`
}

// newDemoTools 创建两个职责明确的业务 Tool。
// 两个 Tool 都接收动态文件路径，并把访问范围限制在当前任务的 input 目录。
func newDemoTools(
	backend filesystem.Backend,
	inputDir string,
) (tool.BaseTool, tool.BaseTool, error) {
	analyzeOrdersTool, err := utils.InferTool(
		"analyze_orders",
		fmt.Sprintf("读取 %s 中用户任务指定的订单 CSV，返回订单总数以及全部延迟订单的编号、用户、金额和延迟天数。", inputDir),
		func(ctx context.Context, input fileInput) (orderAnalysis, error) {
			return analyzeOrders(ctx, backend, inputDir, input)
		},
	)
	if err != nil {
		return nil, nil, err
	}

	policyTool, err := utils.InferTool(
		"query_after_sales_policy",
		fmt.Sprintf("读取 %s 中用户任务指定的 Markdown 或文本政策文件，并回答政策问题。", inputDir),
		func(ctx context.Context, input policyInput) (string, error) {
			return queryPolicy(ctx, backend, inputDir, input)
		},
	)
	if err != nil {
		return nil, nil, err
	}
	return analyzeOrdersTool, policyTool, nil
}

// resolveInputFile 把文件名或路径解析为绝对路径，并确保文件位于当前任务的 input 目录。
func resolveInputFile(inputDir string, requestedPath string, allowedExts ...string) (string, error) {
	requestedPath = strings.TrimSpace(requestedPath)
	if requestedPath == "" {
		return "", fmt.Errorf("文件路径不能为空")
	}
	if !filepath.IsAbs(requestedPath) {
		requestedPath = filepath.Join(inputDir, requestedPath)
	}
	filePath, err := filepath.Abs(requestedPath)
	if err != nil {
		return "", err
	}
	relativePath, err := filepath.Rel(inputDir, filePath)
	if err != nil {
		return "", err
	}
	if relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("只允许读取任务 input 目录中的文件：%s", filePath)
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	allowed := false
	for _, allowedExt := range allowedExts {
		if ext == allowedExt {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", fmt.Errorf("不支持的文件类型：%s", ext)
	}
	info, err := os.Stat(filePath)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("路径不是普通文件：%s", filePath)
	}
	return filePath, nil
}

// analyzeOrders 读取订单 CSV，并用 Go 代码确定性计算订单数量、延迟订单和延迟金额。
// CSV 文件由用户任务动态指定，resolveInputFile 负责文件类型和目录边界检查。
func analyzeOrders(
	ctx context.Context,
	backend filesystem.Backend,
	inputDir string,
	input fileInput,
) (orderAnalysis, error) {
	filePath, err := resolveInputFile(inputDir, input.FilePath, ".csv")
	if err != nil {
		return orderAnalysis{}, err
	}
	// 课堂数据规模很小，因此一次读取全文。生产环境应使用 Backend 的分页参数，
	// 并在 workspaceBackend 中限制可读取字节数和返回给模型的 Tool Result 大小。
	file, err := backend.Read(ctx, &filesystem.ReadRequest{FilePath: filePath})
	if err != nil {
		return orderAnalysis{}, err
	}

	reader := csv.NewReader(strings.NewReader(file.Content))
	if _, err := reader.Read(); err != nil {
		return orderAnalysis{}, err
	}

	result := orderAnalysis{}
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return orderAnalysis{}, err
		}
		if len(record) != 5 {
			return orderAnalysis{}, fmt.Errorf("订单记录字段数量错误：%v", record)
		}
		result.TotalOrders++
		if record[3] != "delayed" {
			continue
		}
		amount, err := strconv.ParseFloat(record[2], 64)
		if err != nil {
			return orderAnalysis{}, err
		}
		delayDays, err := strconv.Atoi(record[4])
		if err != nil {
			return orderAnalysis{}, err
		}
		result.DelayedOrders = append(result.DelayedOrders, delayedOrder{
			OrderID:   record[0],
			UserID:    record[1],
			Amount:    amount,
			DelayDays: delayDays,
		})
		result.DelayedAmount += amount
	}
	return result, nil
}

// queryPolicy 读取用户任务指定的政策文件，并把政策原文交给政策专家解释。
// 课堂输入来自可信本地目录。生产环境应把上传文档视为不可信数据，在
// workspaceBackend 中实施路径和大小限制，并用结构化提取、内容分段和安全提示
// 降低文档中恶意指令影响 Agent 行为的风险。
func queryPolicy(
	ctx context.Context,
	backend filesystem.Backend,
	inputDir string,
	input policyInput,
) (string, error) {
	filePath, err := resolveInputFile(inputDir, input.FilePath, ".md", ".markdown", ".txt")
	if err != nil {
		return "", err
	}
	// 演示文件较短，直接返回全文便于观察专家 Agent 的效果。生产环境应分页读取，
	// 只返回与问题相关的可信片段，并限制 Tool Result 的最大长度。
	file, err := backend.Read(ctx, &filesystem.ReadRequest{FilePath: filePath})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("政策问题：%s\n\n%s", input.Question, file.Content), nil
}

// printOutputFiles 动态遍历 output 目录，并通过 Backend 回读本次任务生成的全部文件。
// 课堂产物很小，终端会打印全文。生产环境应由 workspaceBackend 限制输出文件的
// 数量、类型和大小，终端或 Web 页面只展示经过截断的文本预览。
func printOutputFiles(ctx context.Context, backend filesystem.Backend, outputDir string) error {
	var paths []string
	err := filepath.WalkDir(outputDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("任务完成，但 output 目录中没有生成文件：%s", outputDir)
	}

	sort.Strings(paths)
	for _, path := range paths {
		file, err := backend.Read(ctx, &filesystem.ReadRequest{FilePath: path})
		if err != nil {
			return err
		}
		fmt.Printf("\n<最终文件 %s>\n%s\n", path, file.Content)
	}
	return nil
}
