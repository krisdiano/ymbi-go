package app

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/module"
	"github.com/krisdiano/ymbi-go/internal/service"
)

var columns = []string{"biz_date", "channel_level1", "channel_level2", "channel_level3", "category_level1", "category_level2", "category_level3", "product_id", "product_name", "net_valid_quantity", "net_valid_amount", "net_delivered_quantity", "net_delivered_amount"}

func reader(f io.ReadSeeker) (*csv.Reader, error) {
	// Check the entire file in bounded memory before selecting the decoder.
	b := bufio.NewReader(f)
	valid := true
	for {
		r, n, err := b.ReadRune()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if r == utf8.RuneError && n == 1 {
			valid = false
			break
		}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	var source io.Reader = f
	if !valid {
		source = simplifiedchinese.GB18030.NewDecoder().Reader(f)
	}
	b.Reset(source)
	if p, _ := b.Peek(3); string(p) == "\ufeff" {
		b.Discard(3)
	}
	return csv.NewReader(b), nil
}

func (a *API) upload(c *gin.Context) (any, error) {
	size := a.cfg.Import.Size
	maxBody := size + (128 << 10)
	tooLarge := domain.Fail("FILE_TOO_LARGE", "文件超过上传上限。")
	req := c.Request
	if req.ContentLength > maxBody {
		return nil, tooLarge
	}
	req.Body = http.MaxBytesReader(c.Writer, req.Body, maxBody)
	if err := req.ParseMultipartForm(64 << 10); err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			return nil, tooLarge
		}
		return nil, domain.Invalid("请使用 multipart/form-data 提交文件。")
	}
	form := req.MultipartForm
	if form == nil || len(form.File) != 1 || len(form.File["file"]) != 1 {
		return nil, domain.Invalid("请选择一个 CSV 文件。")
	}
	for _, v := range form.Value {
		if len(v) != 1 {
			return nil, domain.Invalid("请求字段不能重复。")
		}
	}
	h := form.File["file"][0]
	if h.Size > size {
		return nil, tooLarge
	}
	if h.Size == 0 || !strings.HasSuffix(strings.ToLower(h.Filename), ".csv") {
		return nil, domain.Invalid("请选择非空 CSV 文件。")
	}
	f, err := h.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := reader(f)
	if err != nil {
		return nil, err
	}
	if c.FullPath() == "/api/targets/import" {
		return a.importTargets(c, r)
	}
	mode := req.PostForm.Get("mode")
	if mode != "append" && mode != "overwrite" {
		return nil, domain.Invalid("写入方式必须为 append 或 overwrite。")
	}
	idx, err := mapping(r, req.PostForm.Get("mapping"))
	if err != nil {
		return nil, err
	}
	return a.svc.Import(req.Context(), mode, func(yield func(domain.Sale) error) error {
		for i := 1; ; i++ {
			row, err := r.Read()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return domain.Invalid("CSV 第 %d 条数据格式错误。", i)
			}
			v, err := sale(row, idx)
			if err != nil {
				return domain.Invalid("CSV 第 %d 条数据无效，%s", i, err)
			}
			if err = yield(v); err != nil {
				return err
			}
		}
	})
}

func mapping(r *csv.Reader, raw string) ([13]int, error) {
	var idx [13]int
	var m map[string]*string
	headers, err := r.Read()
	if err != nil || json.Unmarshal([]byte(raw), &m) != nil {
		return idx, domain.Invalid("CSV 表头或字段映射无效。")
	}
	pos := map[string]int{}
	for i, h := range headers {
		if _, ok := pos[h]; ok || strings.TrimSpace(h) == "" {
			return idx, domain.Invalid("CSV 表头不能为空或重复。")
		}
		pos[h] = i
	}
	for k, v := range m {
		if v == nil || !slices.Contains(columns, k) {
			return idx, domain.Invalid("不支持的映射字段 %s。", k)
		}
	}
	for i, k := range columns {
		idx[i] = -1
		if m[k] == nil || *m[k] == "" {
			if i == 0 || i == 7 || i >= 9 {
				return idx, domain.Invalid("请匹配必填字段 %s。", k)
			}
			continue
		}
		name := *m[k]
		n, ok := pos[name]
		if !ok {
			return idx, domain.Invalid("列 %s 不存在或已使用。", name)
		}
		idx[i] = n
		delete(pos, name)
	}
	return idx, nil
}

func sale(row []string, idx [13]int) (domain.Sale, error) {
	var v domain.Sale
	var fields [13]string
	for i, n := range idx {
		if n >= 0 {
			fields[i] = strings.TrimSpace(row[n])
			if strings.Contains(fields[i], "\ufffd") {
				return v, domain.Invalid("请检查文件编码。")
			}
		}
	}
	d := fields[0]
	format := "2006-1-2"
	if strings.Contains(d, "/") {
		format = "2006/1/2"
	}
	day, err := time.Parse(format, d)
	if err != nil || day.Year() == 0 {
		return v, domain.Invalid("日期无效。")
	}
	if fields[7] == "" {
		return v, domain.Invalid("商品 ID 不能为空。")
	}
	v.Day = day
	v.Primary = fields[1]
	v.Secondary = fields[2]
	v.Store = fields[3]
	v.Category1 = fields[4]
	v.Category2 = fields[5]
	v.Category3 = fields[6]
	v.ID = fields[7]
	v.Name = fields[8]
	for i := range v.Values {
		v.Values[i], err = module.ParseMetric(i, fields[9+i])
		if err != nil {
			return v, err
		}
	}
	return v, nil
}

func (a *API) importTargets(c *gin.Context, r *csv.Reader) (any, error) {
	month, err := parseDate(c.Request.PostForm.Get("month"), module.Month)
	if err != nil {
		return nil, err
	}
	var items []service.Patch
	for i := 1; ; i++ {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(row) != 6 {
			return nil, domain.Invalid("第 %d 行必须包含 6 列。", i)
		}
		p := service.Patch{Channel: row[0], Name: row[1], Targets: map[string]string{}}
		for j, k := range columns[9:] {
			p.Targets[k] = row[j+2]
		}
		items = append(items, p)
	}
	return a.svc.SaveTargets(c.Request.Context(), month, items, true, false)
}
