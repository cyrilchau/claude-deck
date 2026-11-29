export function BoardSkeleton() {
  return (
    <div className="board" aria-busy="true" aria-label="Loading tickets">
      {[3, 2, 1].map((n, c) => (
        <div className="col" key={c}>
          <div className="col-h">
            <span className="skel" style={{ width: 96 }} />
          </div>
          {Array.from({ length: n }, (_, i) => (
            <div className="card skeleton" key={i}>
              <div className="card-top">
                <span className="skel" style={{ width: 64 }} />
              </div>
              <div className="card-title">
                <span className="skel" style={{ width: '90%', marginBottom: 6 }} />
                <span className="skel" style={{ width: '60%' }} />
              </div>
              <div className="card-foot">
                <span className="skel" style={{ width: 56 }} />
              </div>
            </div>
          ))}
        </div>
      ))}
    </div>
  )
}
