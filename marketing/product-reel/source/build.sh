#!/bin/zsh
# Builds the 30s Dashuri reel from real simulator recordings + the Higgsfield clip + Higgsfield music.
set -e
S=/private/tmp/claude-501/-Users-balakumaaranbharathiyar--claude-spares-spare-ZakbGM/97c4582b-47b4-421a-a8e9-0551feed8f31/scratchpad/reel
RAW=/Users/balakumaaranbharathiyar/Development/projects/dashuri_mvp/marketing/brand-intro/dashuri_intro_9x16_clean.mp4
G=$S/gfx; R=$S/rec; O=$S/out; mkdir -p $O
ENC=(-c:v libx264 -crf 14 -preset medium -pix_fmt yuv420p -r 30 -an)

# screen-ytop 470, screen x 250, frame at (194,414)
SX=250; SY=470; FX=194; FY=414

# --- phone scene builder -------------------------------------------------
# $1 out name, $2 duration, $3 recording, $4 segment list "a-b a-b ...",
# $5 caption png, $6 caption y, $7 background raw start, $8 phone y expr (uses t), $9 extra post filter
phone_scene() {
  local name=$1 dur=$2 rec=$3 segs=$4 cap=$5 capy=$6 bgs=$7 yexpr=$8 post=$9
  local parts="" n=0 labels=""
  for s in ${=segs}; do
    local a=${s%-*} b=${s#*-}
    parts+="[0:v]trim=start=$a:end=$b,setpts=PTS-STARTPTS[s$n];"
    labels+="[s$n]"; n=$((n+1))
  done
  local fy="$yexpr-($SY-$FY)"
  ffmpeg -v error -y -i $R/$rec.mp4 -ss $bgs -i $RAW -loop 1 -i $G/screen_mask.png -loop 1 -i $G/phone_frame.png -loop 1 -i $G/$cap \
    -filter_complex "
      [0:v]fps=30,scale=580:1262:flags=lanczos,format=rgba,split=$n$(for i in $(seq 0 $((n-1))); do printf '[r%d]' $i; done);
      $(for i in $(seq 0 $((n-1))); do s=(${=segs}); seg=${s[$((i+1))]}; printf '[r%d]trim=start=%s:end=%s,setpts=PTS-STARTPTS[s%d];' $i ${seg%-*} ${seg#*-} $i; done)
      ${labels}concat=n=$n:v=1:a=0,trim=duration=${dur}[scr];
      [2:v]format=gray,trim=duration=${dur}[m];
      [scr][m]alphamerge[phone];
      [1:v]setpts=2.0*PTS,fps=30,trim=duration=$dur,scale=1080:1920:flags=lanczos,gblur=sigma=26,eq=brightness=0.02:contrast=1.15:saturation=1.25,format=rgba[bg];
      [bg][phone]overlay=x=$SX:y='$yexpr':shortest=1[a1];
      [3:v]trim=duration=${dur}[fr];
      [a1][fr]overlay=x=$FX:y='$fy'[a2];
      [4:v]format=rgba,trim=duration=$dur,fade=t=in:st=0.35:d=0.5:alpha=1,fade=t=out:st=$(( dur - 0.75 )):d=0.45:alpha=1[cap];
      [a2][cap]overlay=x=0:y=${capy}${post}[v]" \
    -map "[v]" -t $dur $ENC $O/$name.mp4
  echo built $name
}

FLOAT="$SY+5*sin(2*PI*t/3.2)"
RISE="$SY+(1920-$SY)*pow(1-min(t/0.9\,1)\,3)+5*sin(2*PI*t/3.2)"

# S2 Discover 5.5s
phone_scene s2 5.5 discover "4.6-10.1" cap_discover.png 160 5.0 "$RISE" ""
# S3 Connect 6.5s — slow push-in on the ringing screen (hero)
phone_scene s3 6.5 discover "12.5-13.4 14.5-15.9 18.7-20.0 20.0-22.9" cap_connect.png 160 6.5 "$FLOAT" \
  ",zoompan=z='if(gte(in_time\,3.6)\,1+0.16*min((in_time-3.6)/2.9\,1)\,1)':x='iw/2-(iw/zoom/2)':y='ih*0.56-(ih/zoom*0.56)':d=1:s=1080x1920:fps=30"
# S4 Interact 5.45s
phone_scene s4 5.45 chat "4.6-6.2 12.7-13.9 18.0-20.65" cap_interact.png 120 8.0 "$FLOAT" ""
# S5 Diamonds 5.5s
phone_scene s5 5.5 wallet "6.3-8.1 12.2-13.4 14.3-15.6 25.8-27.0" cap_diamonds.png 120 5.5 "$FLOAT" ""

# S1 Hook 4.4s — Higgsfield void/two-lights + hook line + real app icon
ffmpeg -v error -y -i $RAW -loop 1 -i $G/cap_hook.png -loop 1 -i $G/app_icon.png -filter_complex "
  [0:v]trim=duration=4.4,setpts=PTS-STARTPTS,fps=30,scale=1080:1920:flags=lanczos,format=rgba[bg];
  [1:v]format=rgba,trim=duration=4.4,fade=t=in:st=0.3:d=0.8:alpha=1,fade=t=out:st=2.7:d=0.5:alpha=1[cap];
  [2:v]format=rgba,trim=duration=4.4,scale=w='380*(0.82+0.18*min(1\,max(0\,t-3.0)/1.0))':h=-1:eval=frame,fade=t=in:st=3.0:d=0.6:alpha=1[ic];
  [bg][cap]overlay=x=0:y=800[a];
  [a][ic]overlay=x='(W-w)/2':y='(H-h)/2'[v]" -map "[v]" -t 4.4 $ENC $O/s1.mp4
echo built s1

# S6 Brand reveal 5.0s — Higgsfield dissolve-to-glow + DASHURI + tagline + real icon
ffmpeg -v error -y -ss 10.0 -i $RAW -loop 1 -i $G/word.png -loop 1 -i $G/tagline.png -loop 1 -i $G/app_icon.png -filter_complex "
  [0:v]setpts=PTS-STARTPTS,fps=30,tpad=stop_mode=clone:stop_duration=1,trim=duration=5,scale=1080:1920:flags=lanczos,format=rgba[bg];
  [1:v]format=rgba,trim=duration=5,fade=t=in:st=0.7:d=1.1:alpha=1[w];
  [2:v]format=rgba,trim=duration=5,fade=t=in:st=1.6:d=0.9:alpha=1[t];
  [3:v]format=rgba,trim=duration=5,scale=300:-1,fade=t=in:st=2.4:d=0.9:alpha=1[ic];
  [bg][w]overlay=x=0:y=830[a];[a][t]overlay=x=0:y=1070[b];[b][ic]overlay=x=(W-w)/2:y=470[v]" -map "[v]" -t 5 $ENC $O/s6.mp4
echo built s6

# --- assemble with transitions (offsets: 4.0, 9.05, 15.1, 20.1, 25.0) ---
ffmpeg -v error -y -i $O/s1.mp4 -i $O/s2.mp4 -i $O/s3.mp4 -i $O/s4.mp4 -i $O/s5.mp4 -i $O/s6.mp4 -filter_complex "
  [0:v][1:v]xfade=transition=fade:duration=0.4:offset=4.0[x1];
  [x1][2:v]xfade=transition=smoothup:duration=0.45:offset=9.05[x2];
  [x2][3:v]xfade=transition=smoothup:duration=0.45:offset=15.1[x3];
  [x3][4:v]xfade=transition=smoothup:duration=0.45:offset=20.1[x4];
  [x4][5:v]xfade=transition=fade:duration=0.6:offset=25.0,format=yuv420p[v]" -map "[v]" $ENC $O/video.mp4
echo assembled

# --- audio: Higgsfield music + soft UI ticks at real tap moments ---
TICK="aevalsrc='0.55*sin(2*PI*1900*t)*exp(-t*110)+0.35*sin(2*PI*620*t)*exp(-t*60)':s=48000:d=0.12"
ffmpeg -v error -y -i $S/music.mp3 \
  -f lavfi -i "$TICK" -f lavfi -i "$TICK" -f lavfi -i "$TICK" -f lavfi -i "$TICK" -f lavfi -i "$TICK" -f lavfi -i "$TICK" -filter_complex "
  [0:a]aresample=48000,atrim=duration=30,afade=t=in:d=0.3,afade=t=out:st=28.8:d=1.2,volume=0.95[m];
  [1:a]adelay=8200|8200[t1];[2:a]adelay=10200|10200[t2];[3:a]adelay=12050|12050[t3];
  [4:a]adelay=18140|18140[t4];[5:a]adelay=21900|21900[t5];[6:a]adelay=24600|24600[t6];
  [t1][t2][t3][t4][t5][t6]amix=inputs=6:normalize=0,volume=0.22[ticks];
  [m][ticks]amix=inputs=2:normalize=0,alimiter=limit=0.95,atrim=duration=30[a]" -map "[a]" -c:a aac -b:a 256k $O/audio.m4a
ffmpeg -v error -y -i $O/video.mp4 -i $O/audio.m4a -map 0:v -map 1:a -c:v copy -c:a copy -t 30 -movflags +faststart $O/dashuri_reel_30s.mp4
echo done
