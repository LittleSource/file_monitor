package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-toast/toast"
	"golang.org/x/sys/windows"
)

// 添加全局变量存储webhook URL
var feishuWebhookURL string

func main() {
	// 获取飞书 webhook URL（可选）
	reader := bufio.NewReader(os.Stdin)
	fmt.Print("请输入飞书 Webhook URL（可选，直接回车跳过）: ")
	url, _ := reader.ReadString('\n')
	feishuWebhookURL = strings.TrimSpace(url)

	// 获取要监视的文件路径
	filePath := getValidFilePath()

	delaySeconds := getDelaySeconds()

	// 开始监视文件
	watchFile(filePath, delaySeconds)
}

// 检查是否是网络路径
func isNetworkPath(path string) bool {
	// 检查是否是 UNC 路径 (\\server\share\...)
	if strings.HasPrefix(path, "\\\\") {
		return true
	}

	// 检查是否是映射的网络驱动器
	if len(path) >= 2 && path[1] == ':' {
		driveType := windows.GetDriveType(windows.StringToUTF16Ptr(path[:3]))
		return driveType == windows.DRIVE_REMOTE
	}

	return false
}

// 获取有效的文件路径
func getValidFilePath() string {
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("请输入要监视的文件路径: ")
		filePath, err := reader.ReadString('\n')
		if err != nil {
			fmt.Println("读取输入错误，请重试")
			continue
		}

		filePath = strings.TrimSpace(filePath)

		// 检查文件是否存在
		fileInfo, err := os.Stat(filePath)
		if err != nil {
			if os.IsNotExist(err) {
				fmt.Println("文件不存在，请重新输入")
			} else {
				fmt.Printf("检查文件出错: %v\n请重新输入\n", err)
			}
			continue
		}

		if fileInfo.IsDir() {
			fmt.Println("输入的是目录，请输入文件路径")
			continue
		}

		// 如果不是网络路径，提示用户
		if !isNetworkPath(filePath) {
			fmt.Println("提示: 输入的不是网络共享路径，是否继续? (y/n): ")
			confirm, _ := reader.ReadString('\n')
			if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(confirm)), "y") {
				continue
			}
		}

		return filePath
	}
}

// 获取要延迟的秒数
func getDelaySeconds() int64 {
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("请输入要延迟的秒数: ")
		delaySecondsStr, err := reader.ReadString('\n')
		if err != nil {
			fmt.Println("读取输入错误，请重试")
			continue
		}

		delaySecondsStr = strings.TrimSpace(delaySecondsStr)
		delaySeconds, err := strconv.ParseInt(delaySecondsStr, 10, 64)
		if err != nil {
			fmt.Println("输入的不是有效的秒数，请重新输入")
			continue
		}

		return delaySeconds
	}
}

// 监视文件变化
func watchFile(filePath string, delaySeconds int64) {
	// 检查文件初始状态
	fileInfo, err := os.Stat(filePath)
	if err != nil {
		log.Fatal("初始化文件监视失败:", err)
	}

	lastModified := fileInfo.ModTime()
	lastSize := fileInfo.Size()

	// 创建定时器，每秒检查一次
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	fmt.Printf("开始监视文件: %s\n", filePath)
	fmt.Println("按 Ctrl+C 停止监视")

	for range ticker.C {
		currentInfo, err := os.Stat(filePath)
		if err != nil {
			log.Printf("检查文件状态出错: %v\n", err)
			continue
		}

		// 检查修改时间或文件大小是否变化
		if currentInfo.ModTime().After(lastModified) || currentInfo.Size() != lastSize {
			lastModified = currentInfo.ModTime()
			lastSize = currentInfo.Size()

			fmt.Printf("检测到文件更新 - 时间: %v, 大小: %d bytes\n",
				lastModified.Format("2006-01-02 15:04:05"), lastSize)

			time.Sleep(time.Duration(delaySeconds) * time.Second)

			// 自动打开文件
			err := exec.Command("cmd", "/c", "start", "", filePath).Start()
			if err != nil {
				log.Printf("打开文件失败: %v\n", err)
			}
			sendNotification(
				"文件已更新",
				fmt.Sprintf("文件: %s\n更新时间: %s",
					filepath.Base(filePath),
					lastModified.Format("15:04:05")),
				filePath,
			)
		}
	}
}

// 发送 Windows Toast 通知
func sendNotification(title, message string, filePath string) {
	notification := toast.Notification{
		AppID:   "File Watcher",
		Title:   title,
		Message: message,
		Actions: []toast.Action{
			{
				Type:      "protocol",
				Label:     "打开文件",
				Arguments: "file:///" + filepath.ToSlash(filePath), // 将文件路径转换为 URL 格式
			},
		},
	}

	err := notification.Push()
	if err != nil {
		log.Println("Error sending notification:", err)
	}

	if err := sendFeishuNotification("文件已更新", message); err != nil {
		log.Printf("发送飞书通知失败: %v\n", err)
	}
}

// 修改发送飞书通知的函数
func sendFeishuNotification(title, message string) error {
	// 如果webhook URL为空，直接返回
	if feishuWebhookURL == "" {
		return nil
	}

	payload := map[string]interface{}{
		"msg_type": "text",
		"content": map[string]string{
			"text": fmt.Sprintf("%s\n%s", title, message),
		},
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	resp, err := http.Post(feishuWebhookURL, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("飞书通知发送失败，状态码：%d", resp.StatusCode)
	}

	return nil
}
