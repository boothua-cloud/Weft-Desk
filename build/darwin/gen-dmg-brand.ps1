# Generates the branded DMG background (540x380 and @2x 1080x760):
#   build\darwin\dmg-background.png
#   build\darwin\dmg-background@2x.png
# Icon slots in the Finder window are at 28% / 72% of the width, so the arrow
# and copy are laid out around x=151 and x=389 (at 1x).
param(
    [string]$Version = "1.2.2"
)

Add-Type -AssemblyName System.Drawing
$ErrorActionPreference = "Stop"

$here = $PSScriptRoot
$iconPath = Join-Path $here "..\appicon.png"
if (-not (Test-Path $iconPath)) { $iconPath = Join-Path $here "..\..\frontend\public\appicon.png" }
if (-not (Test-Path $iconPath)) { throw "icon not found: $iconPath" }

function Hex([string]$h, [int]$a = 255) {
    $r = [Convert]::ToInt32($h.Substring(0, 2), 16)
    $g = [Convert]::ToInt32($h.Substring(2, 2), 16)
    $b = [Convert]::ToInt32($h.Substring(4, 2), 16)
    return [System.Drawing.Color]::FromArgb($a, $r, $g, $b)
}

function New-Font([string]$name, [float]$px, [bool]$bold) {
    $style = [System.Drawing.FontStyle]::Regular
    if ($bold) { $style = [System.Drawing.FontStyle]::Bold }
    return New-Object System.Drawing.Font($name, $px, $style, [System.Drawing.GraphicsUnit]::Pixel)
}

function Get-RoundPath([float]$x, [float]$y, [float]$w, [float]$h, [float]$r) {
    $p = New-Object System.Drawing.Drawing2D.GraphicsPath
    $d = $r * 2
    $p.AddArc($x, $y, $d, $d, 180, 90)
    $p.AddArc($x + $w - $d, $y, $d, $d, 270, 90)
    $p.AddArc($x + $w - $d, $y + $h - $d, $d, $d, 0, 90)
    $p.AddArc($x, $y + $h - $d, $d, $d, 90, 90)
    $p.CloseFigure()
    return $p
}

function Draw-Center($g, [string]$text, $font, $brush, [float]$y, [float]$w, [float]$h = 60) {
    $sf = New-Object System.Drawing.StringFormat
    $sf.Alignment = [System.Drawing.StringAlignment]::Center
    $sf.LineAlignment = [System.Drawing.StringAlignment]::Near
    $rect = New-Object System.Drawing.RectangleF(0, $y, $w, $h)
    $g.DrawString($text, $font, $brush, $rect, $sf)
    $sf.Dispose()
}

function Render([int]$S, [string]$outPath) {
    $W = 540 * $S
    $H = 380 * $S
    $bmp = New-Object System.Drawing.Bitmap($W, $H, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
    $g.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
    $g.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
    $g.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::AntiAlias

    $rect = New-Object System.Drawing.Rectangle(0, 0, $W, $H)
    $bg = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, (Hex "070D1A"), (Hex "132A55"), 90.0)
    $g.FillRectangle($bg, $rect)
    $bg.Dispose()

    # depth glows
    $glow1 = New-Object System.Drawing.SolidBrush((Hex "3A66D8" 26))
    $g.FillEllipse($glow1, -180 * $S, -220 * $S, 620 * $S, 520 * $S)
    $glow2 = New-Object System.Drawing.SolidBrush((Hex "4C7DF0" 18))
    $g.FillEllipse($glow2, 320 * $S, 210 * $S, 520 * $S, 420 * $S)
    $glow3 = New-Object System.Drawing.SolidBrush((Hex "6B90F0" 12))
    $g.FillEllipse($glow3, 200 * $S, -160 * $S, 360 * $S, 360 * $S)
    $glow1.Dispose(); $glow2.Dispose(); $glow3.Dispose()

    $ring1 = New-Object System.Drawing.Pen((Hex "6B90F0" 30), [float]$S)
    $g.DrawEllipse($ring1, 330 * $S, 230 * $S, 360 * $S, 360 * $S)
    $ring2 = New-Object System.Drawing.Pen((Hex "93B0FF" 22), [float]$S)
    $g.DrawEllipse($ring2, 392 * $S, -120 * $S, 300 * $S, 300 * $S)
    $ring1.Dispose(); $ring2.Dispose()

    # 顶部品牌条：Finder 会把两个 96px 图标画在 y=116..212 这一带（中心
    # y=164、标签在图标下方），品牌标题放顶部，箭头只留在两个图标之间的
    # 空隙里（x=199..341），都不与图标和标签重叠。
    $white = New-Object System.Drawing.SolidBrush((Hex "F4F7FF"))
    $blueLite = New-Object System.Drawing.SolidBrush((Hex "A9C0F5"))
    $fBrand = New-Font "Microsoft YaHei" (20 * $S) $true
    $fTag = New-Font "Microsoft YaHei" (9.5 * $S) $false
    $titleW = $g.MeasureString("云栈", $fBrand).Width
    $tagW = $g.MeasureString("Weft · 桌面客户端", $fTag).Width
    $textW = [Math]::Max($titleW, $tagW)
    $iconS = 38 * $S
    $gap = 11 * $S
    $groupW = $iconS + $gap + $textW
    $gx = ($W - $groupW) / 2
    $gy = 20 * $S

    $halo = New-Object System.Drawing.SolidBrush((Hex "4C7DF0" 40))
    $g.FillEllipse($halo, [float]($gx - 4 * $S), [float]($gy - 4 * $S), [float]($iconS + 8 * $S), [float]($iconS + 8 * $S))
    $halo.Dispose()
    $icon = [System.Drawing.Image]::FromFile($iconPath)
    $g.DrawImage($icon, (New-Object System.Drawing.Rectangle([int]$gx, [int]$gy, [int]$iconS, [int]$iconS)))
    $icon.Dispose()

    $tx = [float]($gx + $iconS + $gap)
    $g.DrawString("云栈", $fBrand, $white, $tx, [float]($gy - 3 * $S))
    $g.DrawString("Weft · 桌面客户端", $fTag, $blueLite, $tx, [float]($gy + 23 * $S))

    # 两个图标之间的拖拽箭头：中心 y=164 对齐图标中心
    $ax1 = 214 * $S
    $ax2 = 312 * $S
    $ay = 164 * $S
    $p1 = New-Object System.Drawing.Point($ax1, $ay)
    $p2 = New-Object System.Drawing.Point($ax2, $ay)
    $lineBrush = New-Object System.Drawing.Drawing2D.LinearGradientBrush($p1, $p2, (Hex "3A5FD0" 90), (Hex "93B0FF"))
    $linePen = New-Object System.Drawing.Pen($lineBrush, [float](3.5 * $S))
    $linePen.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
    $linePen.EndCap = [System.Drawing.Drawing2D.LineCap]::Round
    $g.DrawLine($linePen, $ax1, $ay, $ax2, $ay)
    $linePen.Dispose(); $lineBrush.Dispose()

    $headPts = @(
        (New-Object System.Drawing.Point((306 * $S), (150 * $S))),
        (New-Object System.Drawing.Point((334 * $S), $ay)),
        (New-Object System.Drawing.Point((306 * $S), (178 * $S)))
    )
    $headBrush = New-Object System.Drawing.SolidBrush((Hex "93B0FF"))
    $g.FillPolygon($headBrush, $headPts)
    $headBrush.Dispose()

    # 图标和标签下方：提示胶囊 + 首次打开说明
    $pillW = 250 * $S
    $pillH = 30 * $S
    $pillX = (($W - $pillW) / 2)
    $pillY = 270 * $S
    $pill = Get-RoundPath $pillX $pillY $pillW $pillH (15 * $S)
    $pillFill = New-Object System.Drawing.SolidBrush((Hex "1A2B52"))
    $pillPen = New-Object System.Drawing.Pen((Hex "3C5A9E"), [float]$S)
    $g.FillPath($pillFill, $pill)
    $g.DrawPath($pillPen, $pill)
    $pillFill.Dispose(); $pillPen.Dispose(); $pill.Dispose()

    $fPill = New-Font "Microsoft YaHei" (12 * $S) $false
    $pillText = New-Object System.Drawing.SolidBrush((Hex "DCE7FB"))
    Draw-Center $g "把「云栈」拖到「应用程序」" $fPill $pillText ((270 + 6) * $S) $W (20 * $S)

    # footer hints
    $fFoot = New-Font "Microsoft YaHei" (10 * $S) $false
    $foot = New-Object System.Drawing.SolidBrush((Hex "8FA5CC"))
    Draw-Center $g "首次打开若被拦截：系统设置 → 隐私与安全性 → 仍要打开" $fFoot $foot (316 * $S) $W (16 * $S)

    $fVer = New-Font "Segoe UI" (9 * $S) $false
    $verBrush = New-Object System.Drawing.SolidBrush((Hex "61789F"))
    Draw-Center $g ("v" + $Version) $fVer $verBrush (352 * $S) $W (14 * $S)

    $g.Dispose()
    $bmp.Save($outPath, [System.Drawing.Imaging.ImageFormat]::Png)
    $bmp.Dispose()
}

Render 1 (Join-Path $here "dmg-background.png")
Render 2 (Join-Path $here "dmg-background@2x.png")
Write-Host "generated dmg-background.png and dmg-background@2x.png"
