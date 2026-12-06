package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const ssqOrigin = "https://www.cwl.gov.cn"
const ssqEndpoint = ssqOrigin + "/cwl_admin/front/cwlkj/search/kjxx/findDrawNotice?name=ssq&issueCount=1"

var (
	ssqCodePattern         = regexp.MustCompile(`^[0-9]{7}$`)
	ssqBallPattern         = regexp.MustCompile(`^[0-9]{2}$`)
	ssqAnnouncementPattern = regexp.MustCompile(`^/c/[0-9]{4}/[0-9]{2}/[0-9]{2}/[0-9]+[.]shtml$`)
)

type ssqDraw struct {
	Code            string    `json:"code"`
	Date            string    `json:"date"`
	Red             [6]string `json:"red"`
	Blue            string    `json:"blue"`
	AnnouncementURL string    `json:"announcementUrl,omitempty"`
	Stale           bool      `json:"stale"`
}

type ssqService struct {
	client   *http.Client
	endpoint string
	now      func() time.Time
	mu       sync.Mutex
	draw     ssqDraw
	retryAt  time.Time
	lastErr  error
}

func newSsqService() *ssqService {
	return &ssqService{
		client: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		endpoint: ssqEndpoint,
		now:      time.Now,
	}
}

func (s *ssqService) latest() (ssqDraw, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.now().Before(s.retryAt) {
		draw, err := s.fetch()
		s.lastErr = err
		if err == nil {
			s.draw = draw
			s.retryAt = s.now().Add(90 * time.Second)
		} else {
			s.draw.Stale = true
			s.retryAt = s.now().Add(30 * time.Second)
		}
	}
	if s.draw.Code == "" {
		return ssqDraw{}, s.lastErr
	}
	return s.draw, nil
}

func (s *ssqService) fetch() (ssqDraw, error) {
	response, err := s.client.Get(s.endpoint)
	if err != nil {
		return ssqDraw{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ssqDraw{}, fmt.Errorf("China Welfare Lottery returned HTTP %d", response.StatusCode)
	}

	var payload struct {
		State  *int
		Result []struct {
			Code, Date, Red, Blue, DetailsLink string
		}
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 64<<10))
	if err := decoder.Decode(&payload); err != nil {
		return ssqDraw{}, err
	}
	if payload.State == nil || *payload.State != 0 || len(payload.Result) != 1 {
		return ssqDraw{}, errors.New("missing latest SSQ draw")
	}

	item := payload.Result[0]
	draw := ssqDraw{Code: item.Code, Blue: item.Blue}
	draw.Date, _, _ = strings.Cut(item.Date, "(")
	_, dateErr := time.Parse(time.DateOnly, draw.Date)
	if !ssqCodePattern.MatchString(draw.Code) || dateErr != nil || !validSsqBall(draw.Blue, 16) {
		return ssqDraw{}, errors.New("invalid SSQ issue, date, or blue ball")
	}

	reds := strings.Split(item.Red, ",")
	if len(reds) != len(draw.Red) {
		return ssqDraw{}, errors.New("invalid SSQ red ball count")
	}
	seen := make(map[string]bool, len(reds))
	for i, ball := range reds {
		if !validSsqBall(ball, 33) || seen[ball] {
			return ssqDraw{}, errors.New("invalid SSQ red ball")
		}
		seen[ball] = true
		draw.Red[i] = ball
	}
	if ssqAnnouncementPattern.MatchString(item.DetailsLink) {
		draw.AnnouncementURL = ssqOrigin + item.DetailsLink
	}
	return draw, nil
}

func validSsqBall(ball string, max int) bool {
	n, _ := strconv.Atoi(ball)
	return ssqBallPattern.MatchString(ball) && n >= 1 && n <= max
}

func (s *Server) latestSsqDraw(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	draw, err := s.ssq.latest()
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "双色球开奖结果暂不可用"})
		return
	}
	c.JSON(http.StatusOK, draw)
}
