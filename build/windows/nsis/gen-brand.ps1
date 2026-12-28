# Generates the branded bitmaps for the Windows installer wizard:
#   brand\welcome.bmp  164x314  (welcome / finish page sidebar)
#   brand\header.bmp   150x57   (page header strip)
# Run from anywhere:  powershell -File build\windows\nsis\gen-brand.ps1 -Version 1.2.10
param(
    [string]$Version = "1.2.11-rc2"
)

Add-Type -AssemblyName System.Drawing
$ErrorActionPreference = "Stop"

$nsisDir = $PSScriptRoot
$outDir = Join-Path $nsisDir "brand"
$iconPath = Join-Path $nsisDir "..\..\..\frontend\public\appicon.png"
if (-not (Test-Path $iconPath)) { throw "icon not found: $iconPath" }
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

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

function New-Graphics($bmp) {
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
    $g.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
    $g.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
    $g.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::AntiAlias
    return $g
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

function Draw-Center($g, [string]$text, $font, $brush, [float]$y, [float]$w) {
    $sf = New-Object System.Drawing.StringFormat
    $sf.Alignment = [System.Drawing.StringAlignment]::Center
    $sf.LineAlignment = [System.Drawing.StringAlignment]::Near
    $rect = New-Object System.Drawing.RectangleF(0, $y, $w, 80)
    $g.DrawString($text, $font, $brush, $rect, $sf)
    $sf.Dispose()
}

function Save-Bmp24($src, [string]$path) {
    $w = $src.Width
    $h = $src.Height
    $out = New-Object System.Drawing.Bitmap($w, $h, [System.Drawing.Imaging.PixelFormat]::Format24bppRgb)
    $g2 = [System.Drawing.Graphics]::FromImage($out)
    $g2.CompositingMode = [System.Drawing.Drawing2D.CompositingMode]::SourceOver
    $g2.DrawImage($src, 0, 0, $w, $h)
    $g2.Dispose()
    $out.Save($path, [System.Drawing.Imaging.ImageFormat]::Bmp)
    $out.Dispose()
}

# ---------------------------------------------------------------- sidebar 164x314
$W = 164
$H = 314
$bmp = New-Object System.Drawing.Bitmap($W, $H, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
$g = New-Graphics $bmp

$rect = New-Object System.Drawing.Rectangle(0, 0, $W, $H)
$bg = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, (Hex "070D1A"), (Hex "12254B"), 90.0)
$g.FillRectangle($bg, $rect)
$bg.Dispose()

# Soft brand-blue glows (layered translucent discs give depth without banding)
$glow1 = New-Object System.Drawing.SolidBrush((Hex "3A66D8" 26))
$g.FillEllipse($glow1, -110, -90, 270, 250)
$glow2 = New-Object System.Drawing.SolidBrush((Hex "4C7DF0" 20))
$g.FillEllipse($glow2, -70, 180, 300, 300)
$glow3 = New-Object System.Drawing.SolidBrush((Hex "6B90F0" 14))
$g.FillEllipse($glow3, 60, 230, 190, 190)
$glow1.Dispose(); $glow2.Dispose(); $glow3.Dispose()

# Thin decorative rings
$ring1 = New-Object System.Drawing.Pen((Hex "6B90F0" 34), 1.0)
$g.DrawEllipse($ring1, -44, 196, 208, 208)
$ring2 = New-Object System.Drawing.Pen((Hex "93B0FF" 24), 1.0)
$g.DrawEllipse($ring2, 84, -64, 148, 148)
$ring1.Dispose(); $ring2.Dispose()

# Icon with halo + soft shadow
$halo = New-Object System.Drawing.SolidBrush((Hex "4C7DF0" 40))
$g.FillEllipse($halo, 20, 12, 124, 124)
$halo.Dispose()
$shade = New-Object System.Drawing.SolidBrush((Hex "02060E" 110))
$g.FillEllipse($shade, 44, 106, 76, 12)
$shade.Dispose()

$icon = [System.Drawing.Image]::FromFile($iconPath)
$iconRect = New-Object System.Drawing.Rectangle(42, 26, 80, 80)
$g.DrawImage($icon, $iconRect)
$icon.Dispose()

# Wordmark
$white = New-Object System.Drawing.SolidBrush((Hex "F4F7FF"))
$fTitle = New-Font "Microsoft YaHei" 30 $true
Draw-Center $g "云栈" $fTitle $white 120 $W

$blueLite = New-Object System.Drawing.SolidBrush((Hex "A8BFF2"))
$fWeb = New-Font "Segoe UI" 10 $true
Draw-Center $g "W E F T" $fWeb $blueLite 162 $W

# Accent rule
# three-stop gradient: transparent -> blue -> transparent
$p1 = New-Object System.Drawing.Point(44, 187)
$p2 = New-Object System.Drawing.Point(120, 187)
$lineBrush = New-Object System.Drawing.Drawing2D.LinearGradientBrush($p1, $p2, (Hex "3A5FD0" 0), (Hex "3A5FD0" 0))
$cb = New-Object System.Drawing.Drawing2D.ColorBlend(3)
$cb.Colors = @((Hex "3A5FD0" 0), (Hex "7FA2FF" 255), (Hex "3A5FD0" 0))
$cb.Positions = @([float]0.0, [float]0.5, [float]1.0)
$lineBrush.InterpolationColors = $cb
$linePen = New-Object System.Drawing.Pen($lineBrush, 1.0)
$g.DrawLine($linePen, 44, 187, 120, 187)
$linePen.Dispose(); $lineBrush.Dispose()

# Tagline
$tag = New-Object System.Drawing.SolidBrush((Hex "D6E0F5"))
$fTag = New-Font "Microsoft YaHei" 10 $false
Draw-Center $g "一条隧道，接通所有设备" $fTag $tag 200 $W

# Version pill
$pill = Get-RoundPath 52 266 60 18 9
$pillFill = New-Object System.Drawing.SolidBrush((Hex "1B2C53"))
$pillLine = New-Object System.Drawing.Pen((Hex "3C5A9E"), 1.0)
$g.FillPath($pillFill, $pill)
$g.DrawPath($pillLine, $pill)
$pillFill.Dispose(); $pillLine.Dispose(); $pill.Dispose()

$fVer = New-Font "Segoe UI" 9 $true
$verBrush = New-Object System.Drawing.SolidBrush((Hex "B4C8F5"))
Draw-Center $g ("v" + $Version) $fVer $verBrush 269 $W


$g.Dispose()
Save-Bmp24 $bmp (Join-Path $outDir "welcome.bmp")
$bmp.Dispose()

# ---------------------------------------------------------------- header 150x57
$W = 150
$H = 57
$bmp = New-Object System.Drawing.Bitmap($W, $H, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
$g = New-Graphics $bmp

$rect = New-Object System.Drawing.Rectangle(0, 0, $W, $H)
$bg = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, (Hex "08101F"), (Hex "15316A"), 0.0)
$g.FillRectangle($bg, $rect)
$bg.Dispose()

$sw = New-Object System.Drawing.SolidBrush((Hex "4C7DF0" 26))
$g.FillEllipse($sw, 88, -34, 96, 96)
$sw.Dispose()

$shade = New-Object System.Drawing.SolidBrush((Hex "02060E" 90))
$g.FillEllipse($shade, 15, 43, 32, 6)
$shade.Dispose()

$icon = [System.Drawing.Image]::FromFile($iconPath)
$g.DrawImage($icon, (New-Object System.Drawing.Rectangle(7, 8, 40, 40)))
$icon.Dispose()

$white = New-Object System.Drawing.SolidBrush((Hex "F4F7FF"))
$fTitle = New-Font "Microsoft YaHei" 15 $true
$g.DrawString("云栈", $fTitle, $white, 52, 7)

$blueLite = New-Object System.Drawing.SolidBrush((Hex "9FB6E8"))
$fSub = New-Font "Microsoft YaHei" 8 $false
$g.DrawString("Weft · 隧道客户端", $fSub, $blueLite, 53, 32)

# Bottom accent strip
$p1 = New-Object System.Drawing.Point(0, 56)
$p2 = New-Object System.Drawing.Point($W, 56)
$strip = New-Object System.Drawing.Drawing2D.LinearGradientBrush($p1, $p2, (Hex "3A5FD0"), (Hex "6B90F0"))
$stripPen = New-Object System.Drawing.Pen($strip, 2.0)
$g.DrawLine($stripPen, 0, 55, $W, 55)
$stripPen.Dispose(); $strip.Dispose()

$g.Dispose()
Save-Bmp24 $bmp (Join-Path $outDir "header.bmp")
$bmp.Dispose()

Write-Host ("generated: " + (Join-Path $outDir "welcome.bmp") + " and header.bmp")

# ================================================================ installer UI 520x340
# 自绘安装界面（nsDialogs 全屏位图）：欢迎 / 4 步进度 / 完成，以及 4 张叠在页面上的按钮图。
# 按钮图片直接从对应页面底图上裁出来，所以按钮四角的圆角像素和底图严丝合缝。
$UIW = 520
$UIH = 340
$script:IconImg = [System.Drawing.Image]::FromFile($iconPath)

function Draw-InstallerBg($g, [int]$W, [int]$H) {
    $rect = New-Object System.Drawing.Rectangle(0, 0, $W, $H)
    $bg = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, (Hex "060B17"), (Hex "0E2144"), 90.0)
    $g.FillRectangle($bg, $rect)
    $bg.Dispose()

    # Smooth radial glow behind the hero icon (PathGradientBrush avoids banding)
    $glowPath = New-Object System.Drawing.Drawing2D.GraphicsPath
    $glowPath.AddEllipse(20, -120, 480, 440)
    $pgb = New-Object System.Drawing.Drawing2D.PathGradientBrush($glowPath)
    $pgb.CenterPoint = New-Object System.Drawing.PointF(260, 96)
    $pgb.CenterColor = (Hex "4374E8" 96)
    $cols = New-Object 'System.Drawing.Color[]' 1
    $cols[0] = (Hex "4374E8" 0)
    $pgb.SurroundColors = $cols
    $g.FillPath($pgb, $glowPath)
    $pgb.Dispose(); $glowPath.Dispose()

    # Subtle corner glow for depth
    $glow2 = New-Object System.Drawing.Drawing2D.GraphicsPath
    $glow2.AddEllipse(-150, 190, 360, 300)
    $pgb2 = New-Object System.Drawing.Drawing2D.PathGradientBrush($glow2)
    $pgb2.CenterPoint = New-Object System.Drawing.PointF(20, 330)
    $pgb2.CenterColor = (Hex "3A5FD0" 46)
    $cols2 = New-Object 'System.Drawing.Color[]' 1
    $cols2[0] = (Hex "3A5FD0" 0)
    $pgb2.SurroundColors = $cols2
    $g.FillPath($pgb2, $glow2)
    $pgb2.Dispose(); $glow2.Dispose()

    # Thin decorative rings in opposite corners
    $ring1 = New-Object System.Drawing.Pen((Hex "7FA4FF" 30), 1.0)
    $g.DrawEllipse($ring1, ($W - 80), -220, 380, 380)
    $g.DrawEllipse($ring1, ($W - 20), -170, 280, 280)
    $ring1.Dispose()
    $ring2 = New-Object System.Drawing.Pen((Hex "4C7DF0" 28), 1.0)
    $g.DrawEllipse($ring2, -150, ($H - 150), 300, 300)
    $g.DrawEllipse($ring2, -110, ($H - 120), 220, 220)
    $ring2.Dispose()
}

function Draw-AppIcon($g, [int]$x, [int]$y, [int]$s) {
    $path = Get-RoundPath $x $y $s $s ([float]($s * 0.225))
    $g.SetClip($path)
    $g.DrawImage($script:IconImg, (New-Object System.Drawing.Rectangle($x, $y, $s, $s)))
    $g.ResetClip()
    $path.Dispose()
}

function Draw-Text($g, [string]$text, [string]$fontName, [float]$px, [bool]$bold, [int]$alpha, [string]$hex, [float]$x, [float]$y, [float]$w, [float]$h, [string]$align = "center") {
    $fs = [System.Drawing.FontStyle]::Regular
    if ($bold) { $fs = [System.Drawing.FontStyle]::Bold }
    $font = New-Object System.Drawing.Font($fontName, $px, $fs, [System.Drawing.GraphicsUnit]::Pixel)
    $brush = New-Object System.Drawing.SolidBrush((Hex $hex $alpha))
    $sf = New-Object System.Drawing.StringFormat
    if ($align -eq "left") { $sf.Alignment = [System.Drawing.StringAlignment]::Near }
    elseif ($align -eq "right") { $sf.Alignment = [System.Drawing.StringAlignment]::Far }
    else { $sf.Alignment = [System.Drawing.StringAlignment]::Center }
    $sf.LineAlignment = [System.Drawing.StringAlignment]::Center
    $sf.FormatFlags = [System.Drawing.StringFormatFlags]::NoWrap
    $r = New-Object System.Drawing.RectangleF($x, $y, $w, $h)
    $g.DrawString($text, $font, $brush, $r, $sf)
    $sf.Dispose(); $brush.Dispose(); $font.Dispose()
}

function Draw-VersionTag($g, [string]$v) {
    $x = $UIW - 18 - 58
    $path = Get-RoundPath $x 16 58 20 10
    $fill = New-Object System.Drawing.SolidBrush((Hex "152541"))
    $pen = New-Object System.Drawing.Pen((Hex "2B426C"), 1.0)
    $g.FillPath($fill, $path)
    $g.DrawPath($pen, $path)
    $fill.Dispose(); $pen.Dispose(); $path.Dispose()
    Draw-Text $g ("v" + $v) "Segoe UI" 10.5 $true 200 "A6BEEA" $x 16 58 20 "center"
}

function Draw-PrimaryBtn($g, [float]$x, [float]$y, [float]$w, [float]$h, [string]$label, [bool]$pressed = $false) {
    $r = $h / 2
    $shOff = 5
    if ($pressed) { $shOff = 2 }
    $shPath = Get-RoundPath $x ($y + $shOff) $w $h $r
    $shBrush = New-Object System.Drawing.SolidBrush((Hex "01040C" 120))
    $g.FillPath($shBrush, $shPath)
    $shBrush.Dispose(); $shPath.Dispose()

    $path = Get-RoundPath $x $y $w $h $r
    $rect = New-Object System.Drawing.Rectangle([int]$x, [int]$y, [int]$w, [int]$h)
    if ($pressed) {
        # 按下：整体压暗，文字下沉 1px，阴影收紧，点击有即时反馈
        $gb = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, (Hex "3E68D8"), (Hex "2744A8"), 90.0)
    } else {
        $gb = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, (Hex "6294FF"), (Hex "3B63DD"), 90.0)
    }
    $g.FillPath($gb, $path)
    $gb.Dispose()
    if ($pressed) {
        $pen = New-Object System.Drawing.Pen((Hex "7398F0" 130), 1.0)
    } else {
        $pen = New-Object System.Drawing.Pen((Hex "A9C4FF" 95), 1.0)
    }
    $g.DrawPath($pen, $path)
    $pen.Dispose(); $path.Dispose()
    $ty = $y
    if ($pressed) { $ty = $y + 1 }
    Draw-Text $g $label "Microsoft YaHei" 14 $true 255 "FFFFFF" $x $ty $w $h "center"
}

function Draw-GhostBtn($g, [float]$x, [float]$y, [float]$w, [float]$h, [string]$label, [bool]$pressed = $false) {
    $r = $h / 2
    $path = Get-RoundPath $x $y $w $h $r
    if ($pressed) {
        $fill = New-Object System.Drawing.SolidBrush((Hex "0F1B33"))
        $pen = New-Object System.Drawing.Pen((Hex "3B5B92"), 1.0)
        $textHex = "9DB4DA"
    } else {
        $fill = New-Object System.Drawing.SolidBrush((Hex "192A49"))
        $pen = New-Object System.Drawing.Pen((Hex "30486F"), 1.0)
        $textHex = "C4D4EF"
    }
    $g.FillPath($fill, $path)
    $g.DrawPath($pen, $path)
    $fill.Dispose(); $pen.Dispose(); $path.Dispose()
    $ty = $y
    if ($pressed) { $ty = $y + 1 }
    Draw-Text $g $label "Microsoft YaHei" 11.5 $false 225 $textHex $x $ty $w $h "center"
}

function Draw-Welcome($g, [string]$v, [bool]$buttons, [int]$down = 0) {
    Draw-InstallerBg $g $UIW $UIH
    Draw-VersionTag $g $v
    $halo = New-Object System.Drawing.SolidBrush((Hex "4C7DF0" 44))
    $g.FillEllipse($halo, 190, 12, 140, 140)
    $halo.Dispose()
    Draw-AppIcon $g 212 34 96
    Draw-Text $g "云栈" "Microsoft YaHei" 30 $true 255 "F4F8FF" 0 140 $UIW 42 "center"
    Draw-Text $g "一条隧道，接通所有设备" "Microsoft YaHei" 12.5 $false 225 "A9BCDD" 0 186 $UIW 20 "center"
    if ($buttons) {
        Draw-PrimaryBtn $g 172 226 176 44 "立即安装" ($down -eq 1)
        Draw-GhostBtn $g 218 280 84 28 "取消" ($down -eq 2)
    }
}

function Draw-Progress($g, [string]$v, [int]$pct, [string]$label) {
    Draw-InstallerBg $g $UIW $UIH
    Draw-VersionTag $g $v
    $halo = New-Object System.Drawing.SolidBrush((Hex "4C7DF0" 40))
    $g.FillEllipse($halo, 24, 26, 56, 56)
    $halo.Dispose()
    Draw-AppIcon $g 32 34 40
    Draw-Text $g "正在安装云栈" "Microsoft YaHei" 20 $true 255 "F2F7FF" 86 30 300 38 "left"

    Draw-Text $g $label "Microsoft YaHei" 13 $false 235 "DCE8FB" 40 168 340 22 "left"
    Draw-Text $g ("$pct%") "Segoe UI" 12 $true 220 "8FB2F2" 350 168 130 22 "right"

    $track = Get-RoundPath 40 202 440 8 4
    $tb = New-Object System.Drawing.SolidBrush((Hex "162847"))
    $tp = New-Object System.Drawing.Pen((Hex "2A4267"), 1.0)
    $g.FillPath($tb, $track)
    $g.DrawPath($tp, $track)
    $tb.Dispose(); $tp.Dispose(); $track.Dispose()

    if ($pct -gt 0) {
        $fw = [float][Math]::Max(8, [Math]::Round(436 * $pct / 100.0))
        $fillPath = Get-RoundPath 42 204 $fw 4 2
        $fr = New-Object System.Drawing.Rectangle(42, 204, [int]$fw, 4)
        $fb = New-Object System.Drawing.Drawing2D.LinearGradientBrush($fr, (Hex "4C7EF2"), (Hex "8EB4FF"), 0.0)
        $g.FillPath($fb, $fillPath)
        $fb.Dispose(); $fillPath.Dispose()
    }
}

function Draw-Done($g, [string]$v, [bool]$buttons, [int]$down = 0) {
    Draw-InstallerBg $g $UIW $UIH
    Draw-VersionTag $g $v

    # 安装完成：只留图标（带勾）、标题和两个按钮
    $halo = New-Object System.Drawing.SolidBrush((Hex "4C7DF0" 44))
    $g.FillEllipse($halo, 190, 18, 140, 140)
    $halo.Dispose()
    Draw-AppIcon $g 212 38 96

    # Green check badge on the icon corner
    $cx = 284; $cy = 112; $bs = 30
    $ring = New-Object System.Drawing.SolidBrush((Hex "0A1830"))
    $g.FillEllipse($ring, ($cx - 3), ($cy - 3), ($bs + 6), ($bs + 6))
    $ring.Dispose()
    $badge = New-Object System.Drawing.SolidBrush((Hex "2EC27E"))
    $g.FillEllipse($badge, $cx, $cy, $bs, $bs)
    $badge.Dispose()
    $pen = New-Object System.Drawing.Pen([System.Drawing.Color]::White, 3.2)
    $pen.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
    $pen.EndCap = [System.Drawing.Drawing2D.LineCap]::Round
    $pen.LineJoin = [System.Drawing.Drawing2D.LineJoin]::Round
    $pts = @(
        (New-Object System.Drawing.PointF(($cx + 7.5), ($cy + 15.5))),
        (New-Object System.Drawing.PointF(($cx + 13), ($cy + 21))),
        (New-Object System.Drawing.PointF(($cx + 22.5), ($cy + 9.5)))
    )
    $g.DrawLines($pen, $pts)
    $pen.Dispose()

    Draw-Text $g "安装完成" "Microsoft YaHei" 30 $true 255 "F4F8FF" 0 162 $UIW 42 "center"
    if ($buttons) {
        Draw-PrimaryBtn $g 165 226 190 44 "立即启动云栈" ($down -eq 1)
        Draw-GhostBtn $g 218 282 84 28 "完成" ($down -eq 2)
    }
}

function Save-Crop($src, [int]$x, [int]$y, [int]$w, [int]$h, [string]$path) {
    $crop = New-Object System.Drawing.Bitmap($w, $h, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $g2 = [System.Drawing.Graphics]::FromImage($crop)
    $srcRect = New-Object System.Drawing.Rectangle($x, $y, $w, $h)
    $dstRect = New-Object System.Drawing.Rectangle(0, 0, $w, $h)
    $g2.DrawImage($src, $dstRect, $srcRect, [System.Drawing.GraphicsUnit]::Pixel)
    $g2.Dispose()
    Save-Bmp24 $crop $path
    $crop.Dispose()
}

function Render-Page([string]$name, [scriptblock]$paint) {
    $bmp = New-Object System.Drawing.Bitmap($UIW, $UIH, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $g = New-Graphics $bmp
    & $paint $g
    $g.Dispose()
    return $bmp
}

# welcome
$page = Render-Page "welcome" { param($g) Draw-Welcome $g $Version $true 0 }
Save-Bmp24 $page (Join-Path $outDir "ui-welcome.bmp")
Save-Crop $page 172 226 176 44 (Join-Path $outDir "btn-install.bmp")
Save-Crop $page 218 280 84 28 (Join-Path $outDir "btn-cancel.bmp")
$page.Dispose()

# 按钮按下态（点击时瞬间换上，给点击反馈）
$page = Render-Page "welcome-down-install" { param($g) Draw-Welcome $g $Version $true 1 }
Save-Crop $page 172 226 176 44 (Join-Path $outDir "btn-install-down.bmp")
$page.Dispose()
$page = Render-Page "welcome-down-cancel" { param($g) Draw-Welcome $g $Version $true 2 }
Save-Crop $page 218 280 84 28 (Join-Path $outDir "btn-cancel-down.bmp")
$page.Dispose()

# progress steps
$steps = @(
    @{ n = 1; pct = 8;  label = "正在关闭旧版…" },
    @{ n = 2; pct = 34; label = "正在复制程序文件…" },
    @{ n = 3; pct = 68; label = "正在创建快捷方式…" },
    @{ n = 4; pct = 94; label = "正在配置防火墙与开机自启…" }
)
foreach ($s in $steps) {
    $pct = $s.pct
    $label = $s.label
    $page = Render-Page "step" { param($g) Draw-Progress $g $Version $pct $label }
    Save-Bmp24 $page (Join-Path $outDir ("ui-step" + $s.n + ".bmp"))
    $page.Dispose()
}

# done
$page = Render-Page "done" { param($g) Draw-Done $g $Version $true 0 }
Save-Bmp24 $page (Join-Path $outDir "ui-done.bmp")
Save-Crop $page 165 226 190 44 (Join-Path $outDir "btn-launch.bmp")
Save-Crop $page 218 282 84 28 (Join-Path $outDir "btn-finish.bmp")
$page.Dispose()

$page = Render-Page "done-down-launch" { param($g) Draw-Done $g $Version $true 1 }
Save-Crop $page 165 226 190 44 (Join-Path $outDir "btn-launch-down.bmp")
$page.Dispose()
$page = Render-Page "done-down-finish" { param($g) Draw-Done $g $Version $true 2 }
Save-Crop $page 218 282 84 28 (Join-Path $outDir "btn-finish-down.bmp")
$page.Dispose()

$script:IconImg.Dispose()
Write-Host ("generated installer UI bitmaps in " + $outDir)

