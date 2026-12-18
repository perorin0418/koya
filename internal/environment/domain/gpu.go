package domain

import (
	"errors"
	"strings"
)

// GpuDetection は、ホストで探した GPU のデバイス（REQ-0008-05）。
type GpuDetection struct {
	Devices []string // 渡すデバイス（/dev/kfd、/dev/dri の順）
	GIDs    []int    // デバイスの所有 GID（重複なし）
	Denied  []string // 今のユーザーで読み書きできないデバイス
}

// ErrNoGpuDevice は GPU のデバイスが見つからないときのエラー（REQ-0008-05 の (4)）。
var ErrNoGpuDevice = errors.New("GPU のデバイス（/dev/kfd、/dev/dri）が見つかりません。ドライバ（amdgpu など）が読み込まれているか確かめてください")

// ErrGpuNotLinux は Linux 以外で GPU を探したときのエラー（REQ-0008-06）。
var ErrGpuNotLinux = errors.New("--gpu は Linux でだけ使えます")

// SelectGpu は、コンテナを作るときに GPU を渡すかを、探した結果で決める（POL-0006・REQ-0008-04）。
// mode は auto か on（off のときは呼ばない）。lines は標準エラーに出す行（先頭の koya: を含む）。
// 渡すときは det を返し、渡さないときは nil を返す。
func SelectGpu(mode GpuMode, det *GpuDetection, detectErr error) (use *GpuDetection, lines []string, err error) {
	switch {
	case detectErr != nil && mode == GpuOn:
		return nil, nil, detectErr
	case detectErr != nil:
		return nil, nil, nil
	case len(det.Denied) > 0 && mode == GpuAuto:
		return nil, []string{"koya: GPU がありますが、今のユーザーでは " + strings.Join(det.Denied, ", ") +
			" を開けないため使いません（render・video グループに入るか、--gpu で強制できます）"}, nil
	case len(det.Denied) > 0:
		lines = append(lines, "koya: 警告: 今のユーザーでは "+strings.Join(det.Denied, ", ")+
			" を開けません。コンテナ内でも GPU を使えない可能性があります（sudo usermod -aG render,video $USER でグループに入り、ログインし直してください）")
	}
	lines = append(lines, "koya: GPU（"+strings.Join(det.Devices, ", ")+"）を渡します")
	return det, lines, nil
}
